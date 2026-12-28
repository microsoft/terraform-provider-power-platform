// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/microsoft/terraform-provider-power-platform/internal/constants"
)

// Terraform creates separate resource instances and can reconfigure the provider
// between requests. Coordinate by Dataverse host, not by resource, client or LCID.
// The mutex protects only the map and ownership transitions, never network I/O.
var installations = struct {
	sync.Mutex
	hosts map[string]*installation
}{hosts: make(map[string]*installation)}

type installation struct {
	released chan struct{} // non-nil while one create owns the decision
	code     int64         // nonzero while our submission is unconfirmed
	id       string        // empty if a response was lost
}

var (
	errLanguageBusy       = errors.New("a Dataverse language installation is already running or settling; retry after it finishes")
	errLanguageNotVisible = errors.New("not provisioned")
	errLanguageFailed     = errors.New("failed")
	errLanguageCanceled   = errors.New("canceled")
)

// A nil reservation without an error means we adopted an installed language.
func (c *client) acquireInstallation(ctx context.Context, host string, plan ResourceModel) (*installation, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		installations.Lock()
		job := installations.hosts[host]
		if job == nil {
			job = &installation{}
			installations.hosts[host] = job
		}
		released := job.released
		if released == nil {
			job.released = make(chan struct{})
			installations.Unlock()
			return job, nil
		}
		installations.Unlock()
		// Only contention needs this extra read. Adoption doesn't require
		// ownership, but every write still rechecks under the reservation.
		installed, err := c.installed(ctx, host, plan.LanguageCode.ValueInt64())
		if err != nil || installed {
			return nil, err
		}
		if !plan.WaitForCompletion.ValueBool() {
			return nil, errLanguageBusy
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-released:
		}
	}
}

func (job *installation) release(host string) {
	installations.Lock()
	defer installations.Unlock()
	close(job.released)
	job.released = nil
	if job.code == 0 {
		delete(installations.hosts, host)
	}
}

// A refresh can be the first observation of a no-wait installation. Do not
// retain a stale job if that language is subsequently removed out of band.
func observeInstalled(host string, code int64) {
	installations.Lock()
	defer installations.Unlock()
	if job := installations.hosts[host]; job != nil && job.released == nil && job.code == code {
		delete(installations.hosts, host)
	}
}

// Reconcile a previous submission even when the caller wants a different LCID.
func (c *client) checkInstallation(ctx context.Context, host string, job *installation, code int64) (bool, error) {
	codes, err := c.provisionedLanguages(ctx, host)
	if err != nil {
		return false, err
	}
	if slices.Contains(codes, job.code) {
		job.code, job.id = 0, ""
	}
	return slices.Contains(codes, code), nil
}

// Hold the reservation through confirmation. On no-wait, timeout or a lost
// response, release the caller but keep the submission for the next create.
func (c *client) provisionWhenIdle(ctx context.Context, host string, plan ResourceModel) error {
	job, err := c.acquireInstallation(ctx, host, plan)
	if err != nil || job == nil {
		return err
	}
	defer job.release(host)
	code := plan.LanguageCode.ValueInt64()
	var settled string
	for {
		installed, err := c.checkInstallation(ctx, host, job, code)
		if err != nil || installed {
			return err
		}

		// Prefer our own ID even if the job collection hasn't caught up.
		if job.id != "" {
			if !plan.WaitForCompletion.ValueBool() {
				if err := c.checkNoWaitSubmission(ctx, host, job); err != nil {
					return err
				}
				continue
			}
			target := job.code
			settled = job.id
			err := c.waitForSubmission(ctx, host, job)
			// A terminal result belongs to the submitted LCID. Other
			// requests must recheck the environment, even after failure.
			if target == code || (err != nil && !terminalLanguageFailure(err)) {
				return err
			}
			continue
		}

		blocking, err := c.blockingLanguageJob(ctx, host, settled)
		if err != nil {
			return err
		}
		if blocking.id == "" {
			if job.code != 0 {
				return fmt.Errorf("outcome of provisioning language %d is unknown; check Dataverse before retrying", job.code)
			}
			return c.submitLanguage(ctx, host, plan, job)
		}
		if !plan.WaitForCompletion.ValueBool() {
			return errLanguageBusy
		}

		if blocking.pending && blocking.id == settled {
			// The individual job completed before the collection caught up.
			// Poll without repeating the settling window.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(constants.ENVIRONMENT_LANGUAGE_POLL_INTERVAL):
				continue
			}
		}

		confirmed, err := c.settleLanguageJob(ctx, host, blocking, job, code)
		if err != nil || confirmed {
			return err
		}
		settled = blocking.id
	}
}

type languageJob struct {
	id      string
	pending bool
}

// The job name doesn't identify an LCID. A missing language after settling
// can mean an unrelated job finished, but must never authorize replay of
// our own unconfirmed submission. Return true only for the requested LCID.
func (c *client) settleLanguageJob(ctx context.Context, host string, blocking languageJob, job *installation, code int64) (bool, error) {
	target := code
	if job.code != 0 {
		target = job.code
	}
	var err error
	if blocking.pending {
		err = c.waitForLanguage(ctx, host, blocking.id, target)
	} else {
		err = c.confirmLanguage(ctx, host, target)
	}
	if job.code == 0 && (errors.Is(err, errLanguageNotVisible) || terminalLanguageFailure(err)) {
		return false, nil
	}
	if err != nil || target != code {
		return false, err
	}
	job.code = 0
	return true, nil
}

// A pending job always blocks a write. A recently completed job only needs
// one settling window per decision, even if it still appears on the next read.
func (c *client) blockingLanguageJob(ctx context.Context, host, settled string) (languageJob, error) {
	id, err := c.pendingLanguage(ctx, host)
	if err != nil || id != "" {
		return languageJob{id: id, pending: id != ""}, err
	}
	id, err = c.recentLanguage(ctx, host)
	if id == settled {
		id = ""
	}
	return languageJob{id: id}, err
}

func terminalLanguageFailure(err error) bool {
	return errors.Is(err, errLanguageFailed) || errors.Is(err, errLanguageCanceled)
}

// A no-wait caller can only proceed past a failed or canceled job,
// and must recheck before submitting.
func (c *client) checkNoWaitSubmission(ctx context.Context, host string, job *installation) error {
	_, err := c.languageJobSucceeded(ctx, host, job.id)
	switch {
	case terminalLanguageFailure(err):
		job.code, job.id = 0, ""
		return nil
	case err == nil, languageJobNotFound(err):
		// Even success is busy until the installed list catches up.
		return errLanguageBusy
	default:
		return err
	}
}

// Only forget a locally submitted job on confirmed installation or an
// explicit terminal failure. In particular a timeout is not a failed job.
func (c *client) waitForSubmission(ctx context.Context, host string, job *installation) error {
	err := c.waitForLanguage(ctx, host, job.id, job.code)
	if err == nil || terminalLanguageFailure(err) {
		job.code, job.id = 0, ""
	}
	return err
}

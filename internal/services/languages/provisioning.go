// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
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

func acquireInstallation(ctx context.Context, host string, plan ResourceModel) (*installation, error) {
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

// Hold the reservation through confirmation. On no-wait, timeout or a lost
// response, release the caller but keep the submission for the next create.
func (c *client) provisionWhenIdle(ctx context.Context, host string, plan ResourceModel) error {
	job, err := acquireInstallation(ctx, host, plan)
	if err != nil {
		return err
	}
	defer job.release(host)
	code := plan.LanguageCode.ValueInt64()
	var settled string
	for {
		codes, err := c.provisionedLanguages(ctx, host)
		if err != nil {
			return err
		}
		if slices.Contains(codes, job.code) {
			job.code, job.id = 0, ""
		}
		if slices.Contains(codes, code) {
			return nil
		}

		// Prefer our own ID even if the job collection hasn't caught up.
		if job.id != "" {
			if !plan.WaitForCompletion.ValueBool() {
				return errLanguageBusy
			}
			target := job.code
			settled = job.id
			if err := c.waitForSubmission(ctx, host, job); err != nil {
				return err
			}
			if target == code {
				return nil
			}
			continue
		}

		id, pending, err := c.blockingLanguageJob(ctx, host, settled)
		if err != nil {
			return err
		}
		if id == "" {
			if job.code != 0 {
				return fmt.Errorf("outcome of provisioning language %d is unknown; check Dataverse before retrying", job.code)
			}
			return c.submitLanguage(ctx, host, plan, job)
		}
		if !plan.WaitForCompletion.ValueBool() {
			return errLanguageBusy
		}

		// The job name doesn't identify the LCID. Allow the installed list to
		// settle, then recheck it and the job collection before deciding to POST.
		target := code
		if job.code != 0 {
			target = job.code
		}
		if pending {
			err = c.waitForLanguage(ctx, host, id, target)
		} else {
			err = c.confirmLanguage(ctx, host, target)
		}
		if err != nil && (job.code != 0 || !errors.Is(err, errLanguageNotVisible)) {
			return err
		}
		if err == nil && target == code {
			job.code = 0
			return nil
		}
		settled = id
	}
}

// A pending job always blocks a write. A recently completed job only needs
// one settling window per decision, even if it still appears on the next read.
func (c *client) blockingLanguageJob(ctx context.Context, host, settled string) (id string, pending bool, err error) {
	id, err = c.pendingLanguage(ctx, host)
	if err != nil {
		return "", false, err
	}
	if id != "" {
		if id == settled {
			return "", false, errLanguageBusy
		}
		return id, true, nil
	}
	id, err = c.recentLanguage(ctx, host)
	if id == settled {
		id = ""
	}
	return id, false, err
}

// Only forget a locally submitted job on confirmed installation or an
// explicit terminal failure. In particular a timeout is not a failed job.
func (c *client) waitForSubmission(ctx context.Context, host string, job *installation) error {
	err := c.waitForLanguage(ctx, host, job.id, job.code)
	if err == nil || errors.Is(err, errLanguageFailed) || errors.Is(err, errLanguageCanceled) {
		job.code, job.id = 0, ""
	}
	return err
}

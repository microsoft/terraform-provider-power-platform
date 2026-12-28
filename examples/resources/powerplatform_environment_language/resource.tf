terraform {
  required_providers {
    powerplatform = {
      source = "microsoft/power-platform"
    }
  }
}

provider "powerplatform" {
  use_cli = true
}

# Install German in an existing Dataverse environment with a different base language.
resource "powerplatform_environment_language" "german" {
  environment_id = "00000000-0000-0000-0000-000000000001"
  language_code  = 1031

  wait_for_completion   = true
  cleanup_language_rows = false

  timeouts = {
    create = "3h"
    delete = "3h"
  }
}

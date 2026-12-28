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

resource "powerplatform_environment_group" "example" {
  display_name = "Development"
  description  = "Development environments"
}

resource "powerplatform_environment_group_rule" "canvas" {
  environment_group_id = powerplatform_environment_group.example.id
  rule_id              = "CanvasAppsCodeComponents"
  inputs = jsonencode({
    IsCustomControlsInCanvasAppsEnabled = false
  })
}

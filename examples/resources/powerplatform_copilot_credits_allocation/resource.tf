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

resource "powerplatform_copilot_credits_allocation" "messages" {
  environment_id = "00000000-0000-0000-0000-000000000000"
  entitlement_id = "MCSMessages"
  quantity       = 1000

  enforcement_rules = [{
    rule_type = "TenantPool"
    enabled   = false
  }]
}

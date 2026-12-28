output "copilot_credits_allocation" {
  description = "The current allocation and available Copilot Credits for the environment"
  value       = data.powerplatform_copilot_credits_allocation.messages
}

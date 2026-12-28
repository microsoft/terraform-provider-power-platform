---
page_title: "Authenticating to Power Platform using a Service Principal and OpenID Connect (OIDC) GitHub and Azure DevOps"
subcategory: "Authentication"
description: |-
  <no value>
---

# Authenticating to Power Platform using a Service Principal and OpenID Connect (OIDC) GitHub and Azure DevOps

The Power Platform provider can use a Service Principal with OpenID Connect (OIDC) to authenticate to Power Platform services. By using [Microsoft Entra's workload identity federation](https://learn.microsoft.com/entra/workload-id/workload-identity-federation), your CI/CD pipelines in GitHub or Azure DevOps can access Power Platform resources without needing to manage secrets.

## OpenID Connect (OIDC) Authentication Prerequisites for GitHub Actions

1. [Create an app registration for the Power Platform Terraform Provider](app_registration.md)
1. Register the App Registration with the Power Platform. This task can be performed using [the provider itself](/resources/admin_management_application.md) or [PowerShell](https://learn.microsoft.com/power-platform/admin/powershell-create-service-principal).
1. [Create a trust relationship between your CI/CD pipeline and the app registration](https://learn.microsoft.com/entra/workload-id/workload-identity-federation-create-trust?pivots=identity-wif-apps-methods-azp)
1. Set `POWER_PLATFORM_TENANT_ID` and `POWER_PLATFORM_CLIENT_ID` in the workflow, then enable OIDC in the provider:

    ```terraform
    provider "powerplatform" {
      use_oidc = true
    }
    ```

1. Configure your GitHub Actions Permissions, To use OIDC authentication with GitHub Actions, you need to configure the `permissions` for the workflow. The `id-token` permission is required to allow GitHub to generate an OIDC token for the workflow.
The `contents` permission is required to allow the workflow to access the repository contents.

    ```yaml
    permissions:
      id-token: write
      contents: read
    ```

### Additional Resources about OIDC and GitHub Actions:

* [OpenID Connect authentication with Microsoft Entra ID](https://learn.microsoft.com/entra/architecture/auth-oidc)
* [Configuring OpenID Connect for GitHub and Microsoft Entra ID](https://docs.github.com/en/actions/deployment/security-hardening-your-deployments/configuring-openid-connect-in-azure)
* [Configuring OpenID Connect in cloud providers](https://docs.github.com/en/actions/security-for-github-actions/security-hardening-your-deployments/configuring-openid-connect-in-cloud-providers)

### Authenticating to Power Platform using a Azure DevOps Workload Identity Federation (OIDC)

The Power Platform provider can use [Azure DevOps Workload Identity Federation](https://devblogs.microsoft.com/devops/introduction-to-azure-devops-workload-identity-federation-oidc-with-terraform/) with Azure DevOps pipelines to authenticate to Power Platform services.
Creation of the Service connection in Azure DevOps can be done automatically or manually using an existing APP. Below, we explain both methods.

*Note: For similar hands-off authentication in GitHub and Azure DevOps, the Power Platform Provider also supports the [OIDC authentication method](#authenticating-to-power-platform-using-a-service-principal-with-oidc).*

### Create an app registration with workload identity federation (automatic)

1. Create an Azure Resource Manager Service Connection in Azure DevOps using the [Create an app registration with workload identity federation (automatic)](https://learn.microsoft.com/azure/devops/pipelines/library/connect-to-azure?view=azure-devops#create-an-app-registration-with-workload-identity-federation-automatic). This will automatically create an App Registration with workload identity federation. Once created, you will need the Service Connection ID number that appears below the Service Connection name "ID:XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX", you will also need the Azure "Application (client) ID" of the service connection that you just create.
1. Configure the [App Permissions](guides/app_registration.md).
1. Register the App Registration with the Power Platform. This task can be performed using [the provider itself](/resources/admin_management_application.md) or [PowerShell](https://learn.microsoft.com/power-platform/admin/powershell-create-service-principal).
1. Set the pipeline variable `SERVICE_CONNECTION_ID` to the service connection's GUID. Map these environment variables on the task that runs Terraform:

    ```yaml
    env:
      POWER_PLATFORM_AZDO_SERVICE_CONNECTION_ID: $(SERVICE_CONNECTION_ID)
      ARM_OIDC_REQUEST_TOKEN: $(System.AccessToken)
      SYSTEM_OIDCREQUESTURI: $(System.OidcRequestUri)
    ```

1. Enable OIDC and configure the tenant and client IDs for the service connection:

    ```terraform
    provider "powerplatform" {
      tenant_id = var.tenant_id
      client_id = var.client_id # The client ID for the Azure resource containing the federated credentials for Azure DevOps. Should be an App Registration or a Managed Identity.
      use_oidc = true
    }
    ```

*Note: To Create service connections in Azure DevOps, you need to have the role: "[Application Developer](https://learn.microsoft.com/entra/identity/role-based-access-control/permissions-reference#application-developer)" permission in the project settings. If you don't have this permission, you will need to ask your Azure DevOps administrator to create the service connection for you.*

### Create an app registration with workload identity federation for an existing App Registration or User-assigned managed identity (manual)

1. Create an [App Registration](guides/app_registration.md) or a [User-Managed Identity](https://learn.microsoft.com/entra/identity/managed-identities-azure-resources/overview). This resource will be used to manage the identity federation with Azure DevOps.
1. Register the App Registration or Managed Identity with the Power Platform. This task can be performed using [the provider itself](/resources/admin_management_application.md) or [PowerShell](https://learn.microsoft.com/power-platform/admin/powershell-create-service-principal).
1. [Complete the service connection configuration in Azure and Azure DevOps](https://learn.microsoft.com/azure/devops/pipelines/release/configure-workload-identity?view=azure-devops&tabs=managed-identity). Note that Azure DevOps may automatically generate the federated credential in Azure, depending on your permissions and Azure Subscription configuration.
1. Set the pipeline variable `SERVICE_CONNECTION_ID` to the service connection's GUID. Map these environment variables on the task that runs Terraform:

    ```yaml
    env:
      POWER_PLATFORM_AZDO_SERVICE_CONNECTION_ID: $(SERVICE_CONNECTION_ID)
      ARM_OIDC_REQUEST_TOKEN: $(System.AccessToken)
      SYSTEM_OIDCREQUESTURI: $(System.OidcRequestUri)
    ```

1. Enable OIDC and configure the tenant and client IDs for the service connection:

    ```terraform
    provider "powerplatform" {
      tenant_id = var.tenant_id
      client_id = var.client_id # The client ID for the Azure resource containing the federated credentials for Azure DevOps. Should be an App Registration or a Managed Identity.
      use_oidc = true
    }
    ```


### Configuring Terraform to use OIDC

Now that we have our federated credential for Entra App and ready to use, it's possible to configure Terraform in a few different ways.

**Note: If using the AzureRM Backend you may also need to configure OIDC there too, see the [documentation for the AzureRM Backend](https://developer.hashicorp.com/terraform/language/backend/azurerm) for more information.**

### Environment Variables

You can set `client_id`, `tenant_id` and `use_oidc` in the provider block or use the environment variables below. For each setting, an explicit provider value takes precedence over the corresponding environment variable.

    ```sh
    export POWER_PLATFORM_CLIENT_ID="XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX"
    export POWER_PLATFORM_TENANT_ID="XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX"
    export POWER_PLATFORM_USE_OIDC="true"
    ```

    ```Powershell
    $env:POWER_PLATFORM_CLIENT_ID="XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX"
    $env:POWER_PLATFORM_TENANT_ID="XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX"
    $env:POWER_PLATFORM_USE_OIDC="true"
    ```

### Generic OIDC token

With `use_oidc = true`, if you specify an Azure DevOps service connection ID through `azdo_service_connection_id` or `POWER_PLATFORM_AZDO_SERVICE_CONNECTION_ID`, the provider uses Azure DevOps workload identity federation. If you also supply an ID token or token file, the provider ignores it and issues a warning. To use the supplied token instead, remove the service connection ID.

Without a service connection ID, the provider looks for an ID token in this order:

1. A token supplied through `oidc_token` or `ARM_OIDC_TOKEN`.
2. A file specified by `oidc_token_file_path` or `ARM_OIDC_TOKEN_FILE_PATH`. If the file cannot be read, authentication fails.
3. A request to the OIDC provider. Only this option requires both `oidc_request_token` and `oidc_request_url`. For each omitted setting, the provider checks `ARM_OIDC_REQUEST_TOKEN` or `ARM_OIDC_REQUEST_URL` first, then the corresponding GitHub Actions variable `ACTIONS_ID_TOKEN_REQUEST_TOKEN` or `ACTIONS_ID_TOKEN_REQUEST_URL`.

### Pipeline Example of using OIDC with Azure DevOps with the task `Azure-CLI@2`

Azure DevOps Pipeline snippet for using the Power Platform and Azure provider in an Azure DevOps pipeline. This example uses the [AzureCLI@2](https://learn.microsoft.com/azure/devops/pipelines/tasks/reference/azure-cli-v2?view=azure-pipelines) task to use the Service Connection and run Terraform commands.
Is triggered on changes to the `main` branch and uses a self-hosted agent pool named `your-agent-pool-name`. The pipeline also sets up environment variables for authentication.

```yaml
# Terraform pipeline for Azure DevOps and Power Platform using task "AzureCLI@2"

trigger:
- main

pool: 
  name: "your-agent-pool-name"
  vmImage: ubuntu-latest

variables:
- name: POWER_PLATFORM_CLIENT_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
- name: POWER_PLATFORM_TENANT_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
- name: SERVICE_CONNECTION_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
- name: ARM_CLIENT_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
- name: ARM_SUBSCRIPTION_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
- name: ARM_TENANT_ID
  value: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX

steps:
- task: AzureCLI@2
  displayName: 'Run Terraform Init, Plan, Apply, and Destroy'
  inputs:
    azureSubscription: $(SERVICE_CONNECTION_ID)
    scriptType: bash
    scriptLocation: "inlineScript"
    inlineScript: |
      # export TF_VAR variables for Azure authentication this variables should be set in your terraform code
      export TF_VAR_arm_client_id=$ARM_CLIENT_ID
      export TF_VAR_arm_subscription_id=$ARM_SUBSCRIPTION_ID
      export TF_VAR_arm_tenant_id=$ARM_TENANT_ID
      export ARM_ADO_PIPELINE_SERVICE_CONNECTION_ID=$SERVICE_CONNECTION_ID

      # Terraform CLI installation and commands

  env:
    POWER_PLATFORM_USE_OIDC: "true"
    POWER_PLATFORM_CLIENT_ID: $(POWER_PLATFORM_CLIENT_ID)
    POWER_PLATFORM_TENANT_ID: $(POWER_PLATFORM_TENANT_ID)
    POWER_PLATFORM_AZDO_SERVICE_CONNECTION_ID: $(SERVICE_CONNECTION_ID)
    ARM_OIDC_REQUEST_TOKEN: $(System.AccessToken)
    SYSTEM_OIDCREQUESTURI: $(System.OidcRequestUri)

```

Azure DevOps supplies `System.AccessToken` and `System.OidcRequestUri`. Map them as shown above: the provider passes the job access token to the Azure Pipelines credential, which reads `SYSTEM_OIDCREQUESTURI` to request an ID token. Do not use the job access token as `ARM_OIDC_TOKEN`.


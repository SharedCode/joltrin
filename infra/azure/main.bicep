// Azure Container Apps deployment for tools/httpserver (the joltrin commercial
// billing/Data Manager surface). Deploy at resource-group scope:
//
//   az group create -n <rg> -l <location>
//   az deployment group create -g <rg> -f infra/azure/main.bicep \
//     -p infra/azure/main.parameters.json
//
// Design intent (see PR description for the full tradeoff writeup):
//   - Single Container App revision, pinned to minReplicas=maxReplicas=1.
//     joltrin's embedded B-Tree engine has no documented multi-process
//     write-safety guarantee, and the deployment target is least-cost, so
//     this deploy does not add Azure Cache for Redis to unlock horizontal
//     scaling. CPU/memory/concurrency limits are enforced as guardrails
//     against runaway cost and restart loops, not as autoscaling fan-out.
//   - Azure Monitor native metric alerts (not Managed Prometheus/Grafana)
//     watch CPU%, memory%, and replica restarts, because a managed
//     Prometheus/Grafana stack adds meaningful monthly cost that a
//     single-replica personal-scale deployment doesn't need.
//   - Billing secrets (Stripe keys) live in Key Vault and are injected via
//     secret references, never as plaintext env vars or in source control.

@description('Azure region for all resources.')
param location string = resourceGroup().location

@description('Short environment/app name used as a resource-name prefix.')
param appName string = 'joltrin'

@description('Container image reference, e.g. <acr-login-server>/joltrin:<tag>. Defaults to a public placeholder so the infra can be deployed before the ACR has a real image in it (first-run bootstrap); CI updates the running revision separately via `az containerapp update` once the real image is pushed.')
param containerImage string = 'mcr.microsoft.com/k8se/quickstart:latest'

@description('Email address that receives budget and health alerts.')
param alertEmail string

@description('Monthly cost budget in USD before the 100% alert fires.')
param monthlyBudgetUsd int = 25

@description('Budget start date. Pass the existing one on redeploy, Azure does not allow changing it.')
param budgetStartDate string = utcNow('yyyy-MM-01')

@secure()
@description('Stripe secret key. Stored in Key Vault, never in source control or plain env vars.')
param stripeSecretKey string = ''

@secure()
@description('Stripe webhook signing secret.')
param stripeWebhookSecret string = ''

@secure()
@description('Root admin password used to create the first config on a fresh data volume. Optional; while empty the server waits for the first-run wizard, which a hosted container cannot complete.')
param rootPassword string = ''

@description('Stripe publishable key (not secret, but kept alongside the others for consistency).')
param stripePublishableKey string = ''

@description('Stripe Price ID for the Pro plan (price_...). Not secret. Leave empty until the product exists in Stripe; Pro checkout stays off while it is empty.')
param stripeProPriceId string = ''

@description('Stripe Price ID for the Enterprise plan. Leave empty to keep Enterprise contact-sales.')
param stripeEnterprisePriceId string = ''

@description('Public origin of the deployed app, e.g. https://app.example.com (no trailing slash). Used to build the absolute Stripe success and cancel URLs.')
param publicBaseUrl string = ''

@description('Route checkout through Stripe Managed Payments. The Stripe account must be enrolled or Stripe rejects the checkout session.')
param stripeManagedPayments bool = false

var resourceToken = uniqueString(resourceGroup().id, appName)
var logAnalyticsName = '${appName}-logs-${resourceToken}'
var acrName = replace('${appName}acr${resourceToken}', '-', '')
var kvName = take('${appName}-kv-${resourceToken}', 24)
var envName = '${appName}-env-${resourceToken}'
var containerAppName = '${appName}-app'
var uamiName = '${appName}-acr-pull-identity'
var actionGroupName = '${appName}-alerts'
var storageAccountName = take(replace('${appName}data${resourceToken}', '-', ''), 24)

module logAnalytics 'modules/log-analytics.bicep' = {
  name: 'logAnalytics'
  params: {
    name: logAnalyticsName
    location: location
    retentionInDays: 30 // caps ingestion cost; do not raise without reviewing Log Analytics billing
  }
}

module acr 'modules/container-registry.bicep' = {
  name: 'containerRegistry'
  params: {
    name: acrName
    location: location
  }
}

module identity 'modules/identity.bicep' = {
  name: 'acrPullIdentity'
  params: {
    name: uamiName
    location: location
    acrName: acr.outputs.name
  }
}

module keyVault 'modules/key-vault.bicep' = {
  name: 'keyVault'
  params: {
    name: kvName
    location: location
    principalIdForAccess: identity.outputs.principalId
    stripeSecretKey: stripeSecretKey
    stripeWebhookSecret: stripeWebhookSecret
    rootPassword: rootPassword
    stripePublishableKey: stripePublishableKey
  }
}

module storage 'modules/storage.bicep' = {
  name: 'dataStorage'
  params: {
    name: storageAccountName
    location: location
  }
}

module containerAppsEnv 'modules/container-apps-environment.bicep' = {
  name: 'containerAppsEnvironment'
  params: {
    name: envName
    location: location
    logAnalyticsCustomerId: logAnalytics.outputs.customerId
    logAnalyticsSharedKey: logAnalytics.outputs.primarySharedKey
    storageAccountName: storage.outputs.accountName
    fileShareName: storage.outputs.shareName
  }
}

module containerApp 'modules/container-app.bicep' = {
  name: 'containerApp'
  params: {
    name: containerAppName
    location: location
    environmentId: containerAppsEnv.outputs.id
    dataStorageName: containerAppsEnv.outputs.dataStorageName
    containerImage: containerImage
    acrLoginServer: acr.outputs.loginServer
    userAssignedIdentityId: identity.outputs.id
    userAssignedIdentityClientId: identity.outputs.clientId
    keyVaultUri: keyVault.outputs.uri
    stripeProPriceId: stripeProPriceId
    stripeEnterprisePriceId: stripeEnterprisePriceId
    publicBaseUrl: publicBaseUrl
    stripeManagedPayments: stripeManagedPayments
    stripeEnabled: !empty(stripeSecretKey) && !empty(stripeWebhookSecret)
    rootPasswordEnabled: !empty(rootPassword)
  }
}

module budget 'modules/budget.bicep' = {
  name: 'costBudget'
  params: {
    appName: appName
    alertEmail: alertEmail
    monthlyBudgetUsd: monthlyBudgetUsd
    budgetStartDate: budgetStartDate
  }
}

module alerts 'modules/monitor-alerts.bicep' = {
  name: 'monitorAlerts'
  params: {
    appName: appName
    location: location
    actionGroupName: actionGroupName
    alertEmail: alertEmail
    containerAppId: containerApp.outputs.id
  }
}

output containerAppFqdn string = containerApp.outputs.fqdn
output acrLoginServer string = acr.outputs.loginServer
output keyVaultUri string = keyVault.outputs.uri

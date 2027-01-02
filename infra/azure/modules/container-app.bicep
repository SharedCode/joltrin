@description('Container App name.')
param name string

param location string

param environmentId string

@description('Full image reference: ghcr.io/sharedcode/joltrin:<tag>.')
param containerImage string

param userAssignedIdentityId string
param userAssignedIdentityClientId string
param keyVaultUri string

@description('Stripe Price IDs are identifiers, not secrets, so they are plain env vars. Empty means the plan is not purchasable through checkout.')
param stripeProPriceId string = ''
param stripeEnterprisePriceId string = ''

@description('Public origin of the app (no trailing slash), used for absolute Stripe return URLs.')
param publicBaseUrl string = ''

@description('Sets STRIPE_MANAGED_PAYMENTS so checkout sessions use Stripe Managed Payments.')
param stripeManagedPayments bool = false

var optionalEnv = concat(
  empty(stripeProPriceId) ? [] : [
    {
      name: 'STRIPE_PRO_PRICE_ID'
      value: stripeProPriceId
    }
  ],
  empty(stripeEnterprisePriceId) ? [] : [
    {
      name: 'STRIPE_ENTERPRISE_PRICE_ID'
      value: stripeEnterprisePriceId
    }
  ],
  empty(publicBaseUrl) ? [] : [
    {
      name: 'JOLTRIN_PUBLIC_URL'
      value: publicBaseUrl
    }
  ],
  !stripeManagedPayments ? [] : [
    {
      name: 'STRIPE_MANAGED_PAYMENTS'
      value: 'true'
    }
  ]
)

@description('True when real Stripe secrets were supplied to the deploy. While false the app gets no Key Vault secret references and runs in simulation mode.')
param stripeEnabled bool = false

@description('True when a root bootstrap password was supplied to the deploy. Adds the JOLTRIN_ROOT_PASSWORD secret reference.')
param rootPasswordEnabled bool = false

@description('Name of the managed environment storage (Azure Files share) mounted as the app data directory.')
param dataStorageName string

// At most 1 replica: joltrin's embedded B-Tree engine has no documented
// multi-process write-safety guarantee, and this deployment optimizes for
// lowest cost over horizontal scale. CPU/memory/concurrency limits below
// are guardrails against runaway cost and restart loops on the single
// replica, not an autoscaling fan-out policy. Revisit if/when the engine's
// Redis-backed distributed locking (adapters/redis) is wired in and this
// value is deliberately raised.
//
// minReplicas is 1 so the first visitor does not wait for a cold start. At 0,
// a request after idle timed out at 40 seconds and the next one took 19.
// An idle replica of this size costs about $12 a month (East US, Dec 2026),
// close to half of the monthly budget. Set it back to 0 to save that.
var minReplicas = 1
var maxReplicas = 1

// First segment of the image reference. Only an ACR host needs a registry entry.
// A name with no slash, such as joltrin:latest, has no host in it.
var registryHost = contains(containerImage, '/') ? split(containerImage, '/')[0] : ''

resource containerApp 'Microsoft.App/containerApps@2023-11-02-preview' = {
  name: name
  location: location
  identity: {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${userAssignedIdentityId}': {}
    }
  }
  properties: {
    managedEnvironmentId: environmentId
    configuration: {
      activeRevisionsMode: 'Single'
      // GHCR is public, so no credential. An app still running an older ACR
      // image keeps its registry entry until it has rolled to GHCR.
      registries: endsWith(registryHost, '.azurecr.io') ? [
        {
          server: registryHost
          identity: userAssignedIdentityId
        }
      ] : []
      secrets: concat(stripeEnabled ? [
        {
          name: 'stripe-secret-key'
          keyVaultUrl: '${keyVaultUri}secrets/stripe-secret-key'
          identity: userAssignedIdentityId
        }
        {
          name: 'stripe-webhook-secret'
          keyVaultUrl: '${keyVaultUri}secrets/stripe-webhook-secret'
          identity: userAssignedIdentityId
        }
        {
          name: 'stripe-publishable-key'
          keyVaultUrl: '${keyVaultUri}secrets/stripe-publishable-key'
          identity: userAssignedIdentityId
        }
      ] : [], rootPasswordEnabled ? [
        {
          name: 'joltrin-root-password'
          keyVaultUrl: '${keyVaultUri}secrets/joltrin-root-password'
          identity: userAssignedIdentityId
        }
      ] : [])
      ingress: {
        external: true
        targetPort: 8080
        transport: 'auto'
        allowInsecure: false
      }
    }
    template: {
      containers: [
        {
          name: 'joltrin-httpserver'
          image: containerImage
          // Matches the Dockerfile runtime stage's own values: EXPOSE 8080,
          // ENTRYPOINT sop-server, ENV datapath=/var/lib/sop.
          command: [
            'sop-server'
          ]
          args: [
            '-database'
            '/var/lib/sop'
            '-port'
            '8080'
            '-open-browser=false'
          ]
          env: concat(stripeEnabled ? [
            {
              name: 'STRIPE_SECRET_KEY'
              secretRef: 'stripe-secret-key'
            }
            {
              name: 'STRIPE_WEBHOOK_SECRET'
              secretRef: 'stripe-webhook-secret'
            }
            {
              name: 'STRIPE_PUBLISHABLE_KEY'
              secretRef: 'stripe-publishable-key'
            }
          ] : [], rootPasswordEnabled ? [
            {
              name: 'JOLTRIN_ROOT_PASSWORD'
              secretRef: 'joltrin-root-password'
            }
          ] : [], [
            {
              name: 'AZURE_CLIENT_ID'
              value: userAssignedIdentityClientId
            }
            {
              // The ingress appends the client's address to X-Forwarded-For.
              // Without this every login comes from the proxy's address and
              // 20 failures would lock everyone out.
              name: 'JOLTRIN_TRUST_PROXY_HEADERS'
              value: 'true'
            }
          ], optionalEnv)
          // 0.5 vCPU / 1.0 GiB: matches the requested cost-containment
          // sizing. Combined GB-CPU pairing is one of ACA's valid
          // combinations (0.5 vCPU pairs with 1Gi).
          // The data directory (config.json, stores, billing state) lives on
          // the Azure Files share so it survives restarts and new revisions.
          // uid/gid 65532 is the image's nonroot user. nobrl skips SMB
          // byte-range locks, which Azure Files does not honor for this
          // access pattern; the app is pinned to one replica, so there is
          // only ever one writer.
          volumeMounts: [
            {
              volumeName: 'data'
              mountPath: '/var/lib/sop'
            }
          ]
          resources: {
            cpu: json('0.5')
            memory: '1Gi'
          }
          probes: [
            {
              type: 'Liveness'
              httpGet: {
                path: '/api/health'
                port: 8080
              }
              initialDelaySeconds: 10
              periodSeconds: 30
              failureThreshold: 3
            }
            {
              type: 'Readiness'
              httpGet: {
                path: '/api/ready'
                port: 8080
              }
              initialDelaySeconds: 5
              periodSeconds: 15
              failureThreshold: 3
            }
            {
              type: 'Startup'
              httpGet: {
                path: '/api/health'
                port: 8080
              }
              initialDelaySeconds: 5
              periodSeconds: 5
              failureThreshold: 10
            }
          ]
        }
      ]
      volumes: [
        {
          name: 'data'
          storageType: 'AzureFile'
          storageName: dataStorageName
          mountOptions: 'uid=65532,gid=65532,dir_mode=0770,file_mode=0660,nobrl'
        }
      ]
      scale: {
        minReplicas: minReplicas
        maxReplicas: maxReplicas
        rules: [
          {
            // Concurrency guardrail: with maxReplicas pinned to 1 this
            // does not trigger scale-out, but it documents and caps the
            // per-replica concurrent-request budget the ingress will
            // queue against rather than letting requests pile up
            // unbounded in front of a single instance.
            name: 'http-concurrency-guardrail'
            http: {
              metadata: {
                concurrentRequests: '50'
              }
            }
          }
        ]
      }
    }
  }
}

output id string = containerApp.id
output fqdn string = containerApp.properties.configuration.ingress.fqdn

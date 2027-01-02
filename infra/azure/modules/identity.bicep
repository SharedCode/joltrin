@description('User-assigned managed identity name.')
param name string

param location string

// The app uses this identity to read Key Vault. Its name still says acr-pull
// because renaming it would create a new identity with no vault access.
resource identity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' = {
  name: name
  location: location
}

output id string = identity.id
output principalId string = identity.properties.principalId
output clientId string = identity.properties.clientId

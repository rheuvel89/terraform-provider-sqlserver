provider "azuread" {}

provider "azurerm" {
  features {}
  subscription_id = var.subscription_id
}

provider "docker" {}

provider "local" {}

provider "random" {}

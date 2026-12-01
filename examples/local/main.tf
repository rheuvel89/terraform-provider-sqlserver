terraform {
  required_version = "~> 1.5"
  required_providers {
    docker = {
      source  = "kreuzwerker/docker"
      version = "~> 4.7"
    }
    sqlserver = {
      source  = "rheuvel89/sqlserver"
      version = "0.5.1"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
    time = {
      source  = "hashicorp/time"
      version = "~> 0.10"
    }
  }
}

provider "docker" {}

provider "sqlserver" {
  debug = true
  host  = docker_container.mssql.network_data[0].ip_address
  login {
    username = local.local_username
    password = local.local_password
  }
}

provider "random" {}

#
# Creates a SQL Server running in a docker container on the local machine.
#
locals {
  local_username = "sa"
  local_password = "!!up3R!!3cR37"
}

resource "docker_image" "mssql" {
  name         = "mcr.microsoft.com/mssql/server:2025-latest"
  keep_locally = true
}

resource "docker_container" "mssql" {
  name  = "mssql"
  image = docker_image.mssql.image_id
  env   = ["ACCEPT_EULA=Y", "SA_PASSWORD=${local.local_password}"]
}

resource "time_sleep" "wait_5_seconds" {
  depends_on = [docker_container.mssql]

  create_duration = "5s"
}

#
# Creates a login and user in the SQL Server
#
resource "random_password" "example" {
  keepers = {
    login_name = "testlogin"
    username   = "testuser"
  }
  length  = 32
  special = true
}

resource "sqlserver_login" "example" {
  sql_login {
    login_name = random_password.example.keepers.login_name
    password   = random_password.example.result
  }

  depends_on = [time_sleep.wait_5_seconds]
}

resource "sqlserver_login" "example_with_sid" {
  sql_login {
    login_name = "${random_password.example.keepers.login_name}_sid"
    password   = random_password.example.result
  }
  sid = "0xB7BDEF7990D03541BAA2AD73E4FF18E8"

  depends_on = [time_sleep.wait_5_seconds]
}

resource "sqlserver_user" "example" {
  instance_user {
    username   = random_password.example.keepers.username
    login_name = sqlserver_login.example.sql_login[0].login_name
  }
}

output "login" {
  value = {
    login_name = sqlserver_login.example.sql_login[0].login_name,
    password   = sqlserver_login.example.sql_login[0].password
  }
  sensitive = true
}

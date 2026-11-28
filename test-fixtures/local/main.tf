#
# Creates a SQL Server running in a docker container on the local machine.
#
locals {
  # Pinned (tag + digest) in docker-compose/docker-compose.yml, which Dependabot keeps up to date.
  mssql_image    = yamldecode(file("${path.module}/../../docker-compose/docker-compose.yml")).services.mssql.image
  local_username = "sa"
  local_password = "!!up3R!!3cR37"
}

resource "docker_image" "mssql" {
  name         = local.mssql_image
  keep_locally = true
}

resource "docker_container" "mssql" {
  name  = "mssql"
  image = docker_image.mssql.image_id
  ports {
    internal = 1433
    external = 1433
  }
  env = ["ACCEPT_EULA=Y", "SA_PASSWORD=${local.local_password}", "MSSQL_AGENT_ENABLED=true"]
}


#
# Writes information necessary to log in to the SQL Server to file. This file is used by the Makefile when running acceptance tests.
#
resource "local_sensitive_file" "local_env" {
  filename             = "${path.root}/../../.local.env"
  directory_permission = "0755"
  file_permission      = "0600"
  content              = <<-EOT
                         export TF_ACC_LOCAL=1
                         export TF_SQLSERVER_HOST="localhost"
                         export TF_SQLSERVER_USERNAME='${local.local_username}'
                         export TF_SQLSERVER_PASSWORD='${local.local_password}'
                         EOT
}

provider "aws" {
  region = var.region

  # Stops before any change when the credentials belong to another account.
  allowed_account_ids = [var.account_id]
}

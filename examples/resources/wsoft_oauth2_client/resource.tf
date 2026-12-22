resource "wsoft_oauth2_client" "app" {
  client_name               = "My App"
  redirect_uris             = ["https://example.com/callback"]
  post_logout_redirect_uris = ["https://example.com/"]
  scope                     = "openid profile email offline_access"
}

output "client_id" {
  value = wsoft_oauth2_client.app.id
}

output "client_secret" {
  value     = wsoft_oauth2_client.app.client_secret
  sensitive = true
}

# terraform-provider-wsoft
OAuth2/OIDC クライアントアプリなど、WSOFT アカウントのリソースを管理する Terraform provider

[English](./README.md) | **Japanese**

## What's this?
これは、WSOFT アカウントのリソースをコードで管理するための Terraform provider です。今は OAuth2/OIDC クライアントアプリ（`wsoft_oauth2_client`）を扱えます。設定画面の代わりに、Terraform でアプリの作成・更新・削除・import ができます。

provider は、WSOFT アカウントで発行したアクセストークンを使って動きます。どの所有者（自分か、管理者になっているグループ）を管理するかはトークンで決まり、その所有者のアプリだけを操作できます。

## Usage
まず、WSOFT アカウントの設定画面（開発者向け > アクセストークン）でアクセストークンを作ります。対象とスコープを選び、「新しいトークンを発行してコピー」でトークン（`wsoft_pat_...`）をコピーします。それを環境変数 `WSOFT_PAT` に設定して、Terraform を実行します。

```terraform
terraform {
  required_providers {
    wsoft = {
      source = "wsoft-ws/wsoft"
    }
  }
}

provider "wsoft" {}

resource "wsoft_oauth2_client" "app" {
  client_name   = "My App"
  redirect_uris = ["https://example.com/callback"]
}

output "client_secret" {
  value     = wsoft_oauth2_client.app.client_secret
  sensitive = true
}
```

provider の設定項目は次のとおりです。

**endpoint**
WSOFT アカウントのベース URL。環境変数 `WSOFT_ENDPOINT` でも設定できます。デフォルト値は `https://accounts.wsoft.ws` です。

**token**
アクセストークン（`wsoft_pat_...`）。環境変数 `WSOFT_PAT` でも設定できます。アプリの作成・更新・削除には `wsoft:account:clients:write` スコープが必要です。`terraform plan` だけなら `wsoft:account:clients:read` で足ります。

複数のグループのアプリを管理するときは、グループごとにトークンを発行し、`alias` を付けて provider をトークンの数だけ宣言してください。

アプリの設定を変えると、そのアプリを使っているユーザーには同意画面がもう一度表示されます（`visibility` だけを変えた場合を除く）。また、`client_secret` が state に保存されるのは、この provider で作成したアプリだけです。import したアプリのシークレットは Terraform からは分かりません。

すべての属性は [docs/](./docs/) を見てください。

## Security
脆弱性を見つけた場合は、公開の issue ではなく [security@wsoft.ws](mailto:security@wsoft.ws) に報告してください。

## License
このソフトウェアは、[The MIT License](./LICENSE)のもとで公開します。

Copyright (c) 2026 WSOFT  
Released under the [MIT license](./LICENSE)

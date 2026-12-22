# terraform-provider-wsoft

WSOFT アカウントのリソースを Terraform で管理するための provider です。今は OAuth2/OIDC クライアントアプリ（`wsoft_oauth2_client`）を扱えます。

## 使い方

1. WSOFT アカウントの設定画面（開発者向け > アクセストークン）でアクセストークンを作ります。対象（自分か、管理者になっているグループ）とスコープを選び、「新しいトークンを発行してコピー」で `wsoft_pat_...` を取得します。
   - 作成・更新・削除には `wsoft:account:clients:write` が必要です。`terraform plan` だけなら `wsoft:account:clients:read` で足ります。
2. 環境変数 `WSOFT_PAT` にトークンを設定し、Terraform を実行します。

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
```

provider が操作できるのは、トークンの対象が所有するアプリだけです。

### 注意

- アプリの設定を変えると、そのアプリを使っているユーザーには同意画面がもう一度表示されます（`visibility` だけを変えた場合を除く）。
- `client_secret` は、この provider で作成したときだけ state に保存されます。import したアプリのシークレットは Terraform からは分かりません。

詳しくは [docs/](docs/) を見てください。

## 開発

```sh
go build ./...
go test ./...   # terraform コマンドが PATH にあること
```

テストは偽の API サーバーを相手に、実際に `terraform` を動かします。

## リリース

[tagpr](https://github.com/Songmu/tagpr) を使っています。`main` に push するたびに、次のバージョンのリリース PR が作られます（または更新されます）。その PR をマージするとタグが打たれ、同じワークフローの中で goreleaser がビルド・署名してリリースを作ります。

- バージョンは、既定ではパッチが上がります。マイナーやメジャーを上げたいときは、リリース PR に `tagpr:minor` / `tagpr:major` のラベルを付けます。
- 署名のため、リポジトリのシークレットに `GPG_PRIVATE_KEY` と `PASSPHRASE` が必要です。Terraform Registry には、その GPG の公開鍵を登録してください。

## ライセンス

MIT

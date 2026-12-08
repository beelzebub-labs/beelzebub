[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — オープンソースのデセプションフレームワーク](../public/readme/cover.svg)

# Beelzebub

**オープンソースのデセプションフレームワーク。**

リアルなデコイを展開し、攻撃者の挙動を観測し、そのやり取りをセキュリティ上の証跡に変えます。

**[Beelzebub Platform を見る](https://beelzebub.ai/products/beelzebub-cloud/)** · [ドキュメント](https://docs.beelzebub.ai/ja) · [クイックスタート](#はじめに)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub は、デコイサービスに向けられたアクティビティを調査するための、柔軟に構成できる手段をセキュリティチームに提供します。攻撃者が遭遇する環境を定義し、その応答方法を選び、やり取りを記録して調査に役立てることができます。フレームワーク単体で運用することも、Beelzebub Platform に接続することも可能です。

## Beelzebub を選ぶ理由

- **環境に合ったデコイを展開。** サービス、ルート、応答ルールを YAML で定義します。予測可能な挙動には静的ハンドラーを、適応的なやり取りには LLM による応答を利用できます。独自の挙動が必要な場合は、信頼できる Go プラグインでランタイムを拡張できます。
- **接触後に何が起きたかを観測。** プロトコルに応じて、コマンド、HTTP リクエストの詳細、セッションのコンテキストなど、デコイとのやり取りから証跡を取得します。サービスに向けられたアクティビティの記録をアナリストに提供し、調査を支援します。
- **証跡をワークフローに取り込む。** ログをローカルで確認する、構造化イベントを RabbitMQ に発行する、あるいは Beelzebub Platform へのレポートを有効にすることができます。`core.prometheus.enabled: true` で Prometheus メトリクスを有効にすると、ランタイムのアクティビティを監視できます。デフォルトではメトリクスのリスナーは無効で、ポートをバインドしません。

## 動作を見る

LLM を利用したデコイが攻撃者の入力に応答する様子をご覧ください。このデモは、生成された応答によって、固定のコマンドハンドラーだけでは続かないやり取りを継続できることを示しています。

![LLM を利用した Beelzebub のデコイが攻撃者の入力に応答するデモ](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## 仕組み

[![インタラクションはデコイサービスに到達し、Beelzebub ランタイムから応答を受け取り、セキュリティイベントを生成します。YAML 設定は検証を経てランタイムに読み込まれ、Go プラグインはランタイムにコンパイルされてサービスと応答を拡張します。イベントはログに出力され、オプションで RabbitMQ または Platform へレポートされます。Prometheus はメトリクスを別途公開します。](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

サービスとルールを YAML で定義し、設定を検証してからランタイムを起動します。信頼できる Go プラグインはランタイムにコンパイルされ、サービスと応答を拡張します。各サービスは受信したインタラクションを処理し、設定されたイベント出力を通じて証跡を送出します。LLM による応答にはプロバイダーの設定が必要ですが、静的ハンドラーはプロバイダーなしで動作します。

このフレームワークは **SSH、HTTP、TCP、TELNET、MCP** をサポートしています。MCP デコイはおとりのツールを公開し、管理された環境でのエージェントテスト中に不審な呼び出しを観測可能にします。プロンプトインジェクションの試行を示す証跡を得られる場合がありますが、すべての試行の検知を保証するものではありません。

デプロイ方法には、ローカルの Go バイナリ、Docker Compose、Helm を使った Kubernetes があります。ランタイムの挙動と拡張の境界については、[アーキテクチャガイド](https://docs.beelzebub.ai/ja/concepts/architecture)を参照してください。

## デコイを見てみる

まずは [configurations/services](../../configurations/services) にある **18 種類のサンプル設定**のいずれかから始めましょう。YAML ファイルを開いてルールを確認し、自分の環境に合わせて調整してください。

| カテゴリ | デコイの例 |
| --- | --- |
| リモートアクセス | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress (LLM フォールバック)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [HTTP メソッド](../../configurations/services/http-methods-8081.yaml) · [Apache ディレクトリ迷路](../../configurations/services/http-maze-8888.yaml) |
| データベースとキャッシュ | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| ネットワークサービス | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| AI エージェント | [MCP おとりツール](../../configurations/services/mcp-8000.yaml) |

サンプルは、バナーや特定の応答を返すだけのものから、対話的なやり取りを行うものまでさまざまです。**LLM** のサンプルにはプロバイダーの設定が必要で、WordPress ではキャッチオールルートに LLM を使用します。サンプルを追加で有効にする場合は、デプロイ環境のポートマッピングを確認してください。

## はじめに

必要なものは **Git、シェル、Compose v2 を備えた Docker Engine** です。設定されたすべてのリスナーについて許可を得た、**隔離されたラボ用ホスト**を使用してください。インストーラーは、特権ポートを含むサンプルサービス一式を起動します。Linux では**ホストネットワーク**を有効にする場合があり、このモードでは Docker によるネットワーク分離は行われません。

サービスをインターネットに公開する前に、ダミーの認証情報を使用し、[本番環境の安全性ガイド](https://docs.beelzebub.ai/ja/operations/production-safety)を確認してください。

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

Platform へのレポートは任意です。単体で実行する場合は、プロンプトが表示されたら Platform トークンを空欄のままにしてください。ランタイムはリスナーを起動する前に設定を検証します。

デフォルトの HTTP デコイをテストし、ログを確認します。

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

同梱の HTTP サンプルは、ポート 8080 で **`401 Unauthorized`** を返します。これはデコイに設定された応答であり、リスナーに到達できていることを示します。インストーラーが使用中のポートをスキップした場合は、テストの前に競合を解消してください。ログの追跡を止めるには `Ctrl+C` を押します。

作業が終わったらラボを停止します。

```bash
docker compose down
```

単一サービスの構成や別のデプロイ方法については、[インストールガイド](https://docs.beelzebub.ai/ja/getting-started/installation)を参照してください。

## Beelzebub Platform

オープンソースのフレームワークは基盤であり、単体でデプロイ、運用、拡張できます。**Beelzebub Platform** は、複数の環境にまたがるデセプションを統合的に管理し、ランタイムの証跡をより広範なセキュリティワークフローにつなげたいチーム向けのマネージド製品です。

Platform のデプロイ、調査、レポートの各機能を確認し、チームの要件にどう適合するかをご覧ください。

**[Beelzebub Platform を見る →](https://beelzebub.ai/products/beelzebub-cloud/)**

## リソースとコミュニティ

- **[ドキュメント](https://docs.beelzebub.ai/ja):** 設定、プロトコル、運用、インテグレーション、レシピ。
- **[プラグイン開発](https://docs.beelzebub.ai/ja/plugins/authoring):** 公開されている Go SDK で拡張機能を作成できます。プラグインはインプロセスで実行されるため、ソースを確認し、信頼できるバージョンに固定してください。
- **[コントリビューション](../../CONTRIBUTING.md):** [行動規範](../../CODE_OF_CONDUCT.md)に従って、コード、サンプル、ドキュメントで貢献できます。脆弱性は [SECURITY.md](../../SECURITY.md) を通じて非公開で報告してください。

開発には、[go.mod](../../go.mod) で宣言されているバージョンの Go、Git、Make を使用します。`make build` でビルドし、ランタイムへの変更を提出する前に `make test.unit`、`go vet ./...`、`make validate-all` を実行してください。結合テストとその Docker 依存関係については、[開発ワークフロー](https://docs.beelzebub.ai/ja/contributing/development)で説明しています。

オープンソース支援プログラムを通じてツールを提供し、開発を支えてくださっている [JetBrains](https://jb.gg/OpenSourceSupport) に感謝します。

[GNU General Public License v3.0](../../LICENSE) の下でライセンスされています。

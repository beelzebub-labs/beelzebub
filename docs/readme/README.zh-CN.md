[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — 开源欺骗防御框架](../public/readme/cover.svg)

# Beelzebub

**开源欺骗防御框架。**

部署逼真的诱饵，观察攻击者行为，将交互转化为安全证据。

**[了解 Beelzebub Platform](https://beelzebub.ai/products/beelzebub-cloud/)** · [文档](https://docs.beelzebub.ai/zh) · [快速开始](#快速开始)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub 为安全团队提供了一种可配置的方式，用于研究针对诱饵服务的活动。你可以定义攻击者所面对的环境，选择其响应方式，并捕获交互过程以供调查。该框架既可独立运行，也可接入 Beelzebub Platform。

## 为什么选择 Beelzebub

- **部署贴合自身环境的诱饵。** 使用 YAML 定义服务、路由和响应规则。需要可预测的行为时使用静态处理器，需要自适应交互时使用由 LLM 驱动的响应。需要自定义行为时，可通过受信任的 Go 插件扩展运行时。
- **观察接触之后发生的一切。** 从诱饵交互中捕获证据，根据协议不同，包括命令、HTTP 请求详情和会话上下文。为分析人员提供针对该服务的活动记录，以支持调查工作。
- **将证据纳入你的工作流。** 在本地查看日志，将结构化事件发布到 RabbitMQ，或启用 Beelzebub Platform 上报。通过 `core.prometheus.enabled: true` 启用 Prometheus 指标以监控运行时活动；默认情况下，指标监听器处于禁用状态，不绑定任何端口。

## 实际效果演示

观看由 LLM 驱动的诱饵如何响应攻击者的输入。该演示展示了生成式响应如何让交互持续下去，而不局限于一组固定的命令处理器。

![由 LLM 驱动的 Beelzebub 诱饵响应攻击者输入的演示](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## 工作原理

[![交互到达诱饵服务，由 Beelzebub 运行时返回响应，并产生安全事件。YAML 配置经过校验后提供给运行时；Go 插件被编译进运行时，用于扩展服务和响应。事件写入日志，并可选择上报到 RabbitMQ 或 Platform，而 Prometheus 则单独暴露指标。](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

使用 YAML 定义服务和规则，校验配置，然后启动运行时。受信任的 Go 插件会被编译进运行时，用于扩展服务和响应。每个服务负责处理传入的交互，并通过已配置的事件输出产出证据。LLM 响应需要配置提供商；静态处理器则无需提供商即可运行。

该框架支持 **SSH、HTTP、TCP、TELNET 和 MCP**。MCP 诱饵会暴露诱饵工具，使可疑的调用在受控的智能体测试中变得可观测。它们可以为提示词注入尝试提供证据，但并不保证能检测到每一次尝试。

部署方式包括本地 Go 二进制文件、Docker Compose，以及基于 Helm 的 Kubernetes 部署。有关运行时行为和扩展边界，请参阅[架构指南](https://docs.beelzebub.ai/zh/concepts/architecture)。

## 探索诱饵

从 [configurations/services](../../configurations/services) 中的 **18 个示例配置**之一入手。打开某个 YAML 文件查看其规则，并根据你的环境进行调整。

| 类别 | 示例诱饵 |
| --- | --- |
| 远程访问 | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress（LLM 兜底）](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [HTTP 方法](../../configurations/services/http-methods-8081.yaml) · [Apache 目录迷宫](../../configurations/services/http-maze-8888.yaml) |
| 数据库与缓存 | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| 网络服务 | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| 物联网 | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| AI 智能体 | [MCP 诱饵工具](../../configurations/services/mcp-8000.yaml) |

示例涵盖从 banner 和特定响应到交互式会话的各种场景。带 **LLM** 标记的示例需要配置提供商；WordPress 示例将其用于兜底路由。启用更多示例时，请检查你的部署中的端口映射。

## 快速开始

你需要 **Git、shell，以及带有 Compose v2 的 Docker Engine**。请使用一台**隔离的实验主机**，并确保所有已配置的监听器均已获得授权：安装脚本会启动一组示例服务，其中包括特权端口。在 Linux 上，它可能会启用**主机网络模式**；在该模式下 Docker 不提供网络隔离。

在将服务暴露到互联网之前，请使用虚构的凭据，并阅读[生产安全指南](https://docs.beelzebub.ai/zh/operations/production-safety)。

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

Platform 上报是可选的。若要独立运行，请在提示输入 Platform 令牌时留空。运行时会在启动监听器之前校验其配置。

测试默认的 HTTP 诱饵并查看其日志：

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

内置的 HTTP 示例会在 8080 端口返回 **`401 Unauthorized`**。这是该诱饵配置的响应，表明监听器可以访问。如果安装脚本跳过了某个被占用的端口，请先解决冲突再进行测试。按 `Ctrl+C` 停止跟踪日志。

完成后停止实验环境：

```bash
docker compose down
```

如需单服务部署或其他部署方式，请参照[安装指南](https://docs.beelzebub.ai/zh/getting-started/installation)。

## Beelzebub Platform

开源框架是基础：你可以独立地部署、运维和扩展它。**Beelzebub Platform** 是一款托管产品，面向需要跨环境协调欺骗防御，并将运行时证据接入更广泛安全工作流的团队。

了解该平台的部署、调查和报告能力，看看它们如何满足你团队的需求。

**[了解 Beelzebub Platform →](https://beelzebub.ai/products/beelzebub-cloud/)**

## 资源与社区

- **[文档](https://docs.beelzebub.ai/zh)：** 配置、协议、运维、集成和实践示例。
- **[插件开发](https://docs.beelzebub.ai/zh/plugins/authoring)：** 使用公开的 Go SDK 构建扩展。插件在进程内执行；请审查其源码并锁定受信任的版本。
- **[参与贡献](../../CONTRIBUTING.md)：** 在遵守[行为准则](../../CODE_OF_CONDUCT.md)的前提下贡献代码、示例或文档。请通过 [SECURITY.md](../../SECURITY.md) 私下报告漏洞。

进行开发时，请使用 [go.mod](../../go.mod) 中声明的 Go 版本，以及 Git 和 Make。使用 `make build` 构建；在提交运行时相关的变更之前，请运行 `make test.unit`、`go vet ./...` 和 `make validate-all`。[开发工作流](https://docs.beelzebub.ai/zh/contributing/development)涵盖了集成测试及其 Docker 依赖。

感谢 [JetBrains](https://jb.gg/OpenSourceSupport) 通过其开源支持计划提供工具，支持本项目的开发。

基于 [GNU General Public License v3.0](../../LICENSE) 许可发布。

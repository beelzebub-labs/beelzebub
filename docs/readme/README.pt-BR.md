[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — framework de deception open source](../public/readme/cover.svg)

# Beelzebub

**Framework de deception open source.**

Implante decoys realistas. Observe o comportamento do atacante. Transforme interações em evidências de segurança.

**[Conheça o Beelzebub Platform](https://beelzebub.ai/products/beelzebub-cloud/)** · [Documentação](https://docs.beelzebub.ai/pt) · [Início rápido](#primeiros-passos)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

O Beelzebub oferece às equipes de segurança uma forma configurável de estudar a atividade direcionada a serviços decoy. Defina o ambiente que o atacante encontra, escolha como ele responde e capture a interação para investigação. Execute o framework de forma independente ou conecte-o ao Beelzebub Platform.

## Por que o Beelzebub

- **Implante decoys que se encaixam no seu ambiente.** Defina serviços, rotas e regras de resposta em YAML. Use handlers estáticos para um comportamento previsível ou respostas geradas por LLM para interações adaptativas. Estenda o runtime com plugins Go confiáveis quando precisar de comportamento personalizado.
- **Observe o que acontece depois do contato.** Capture evidências das interações com os decoys, incluindo comandos, detalhes das requisições HTTP e contexto da sessão, conforme o protocolo. Entregue aos analistas um registro da atividade direcionada ao serviço para apoiar a investigação.
- **Leve as evidências para o seu fluxo de trabalho.** Inspecione os logs localmente, publique eventos estruturados no RabbitMQ ou habilite o envio de relatórios ao Beelzebub Platform. Habilite as métricas do Prometheus com `core.prometheus.enabled: true` para monitorar a atividade do runtime; por padrão, o listener de métricas fica desabilitado e não abre nenhuma porta.

## Veja em ação

Veja um decoy com LLM respondendo às entradas de um atacante. A demonstração ilustra como respostas geradas conseguem sustentar uma interação além de um conjunto fixo de handlers de comando.

![Demonstração de um decoy do Beelzebub com LLM respondendo às entradas de um atacante](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## Como funciona

[![As interações chegam aos serviços decoy, recebem respostas do runtime do Beelzebub e geram eventos de segurança. A configuração YAML alimenta o runtime após a validação; os plugins Go são compilados no runtime para estender serviços e respostas. Os eventos vão para os logs, com envio opcional ao RabbitMQ ou ao Platform, enquanto o Prometheus expõe as métricas separadamente.](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

Defina serviços e regras em YAML, valide a configuração e inicie o runtime. Plugins Go confiáveis são compilados no runtime para estender serviços e respostas. Cada serviço trata as interações recebidas e emite evidências pela saída de eventos configurada. As respostas por LLM exigem um provedor configurado; os handlers estáticos funcionam sem ele.

O framework oferece suporte a **SSH, HTTP, TCP, TELNET e MCP**. Os decoys MCP expõem ferramentas-isca que tornam observáveis as invocações suspeitas durante testes controlados de agentes. Eles podem fornecer evidências de tentativas de prompt injection; não garantem a detecção de todas as tentativas.

As opções de implantação incluem um binário Go local, Docker Compose e Kubernetes com Helm. Consulte o [guia de arquitetura](https://docs.beelzebub.ai/pt/concepts/architecture) para conhecer o comportamento do runtime e os limites de extensão.

## Explore os decoys

Comece por uma das **18 configurações de exemplo** em [configurations/services](../../configurations/services). Abra um arquivo YAML para inspecionar as regras e adaptá-lo ao seu ambiente.

| Categoria | Decoys de exemplo |
| --- | --- |
| Acesso remoto | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress (fallback com LLM)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [Métodos HTTP](../../configurations/services/http-methods-8081.yaml) · [Labirinto de diretórios Apache](../../configurations/services/http-maze-8888.yaml) |
| Bancos de dados e caches | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| Serviços de rede | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| Agentes de IA | [Ferramentas-isca MCP](../../configurations/services/mcp-8000.yaml) |

Os exemplos vão de banners e respostas selecionadas a trocas interativas. Os exemplos com **LLM** exigem um provedor configurado; o WordPress o utiliza na rota catch-all. Confira os mapeamentos de portas da sua implantação ao habilitar exemplos adicionais.

## Primeiros passos

Você precisa de **Git, um shell e Docker Engine com Compose v2**. Use um **host de laboratório isolado**, com autorização para todos os listeners configurados: o instalador inicia um conjunto de serviços de exemplo, incluindo portas privilegiadas. No Linux, ele pode habilitar o **host networking**; nesse modo, o Docker não oferece isolamento de rede.

Use credenciais sintéticas e leia o [guia de segurança em produção](https://docs.beelzebub.ai/pt/operations/production-safety) antes de expor serviços à internet.

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

O envio de relatórios ao Platform é opcional. Deixe o token do Platform em branco quando solicitado para executar de forma independente. O runtime valida a configuração antes de iniciar os listeners.

Teste o decoy HTTP padrão e inspecione os logs:

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

O exemplo HTTP incluído deve responder **`401 Unauthorized`** na porta 8080. Essa é a resposta configurada do decoy e confirma que o listener está acessível. Se o instalador tiver ignorado uma porta ocupada, resolva o conflito antes de testar. Pressione `Ctrl+C` para parar de acompanhar os logs.

Encerre o laboratório ao terminar:

```bash
docker compose down
```

Para uma configuração com um único serviço ou outro método de implantação, siga o [guia de instalação](https://docs.beelzebub.ai/pt/getting-started/installation).

## Beelzebub Platform

O framework open source é a base: implante, opere e estenda-o de forma independente. O **Beelzebub Platform** é o produto gerenciado para equipes que precisam coordenar a deception entre ambientes e conectar as evidências do runtime a um fluxo de trabalho de segurança mais amplo.

Conheça os recursos de implantação, investigação e relatórios da plataforma e veja como eles atendem aos requisitos da sua equipe.

**[Conheça o Beelzebub Platform →](https://beelzebub.ai/products/beelzebub-cloud/)**

## Recursos e comunidade

- **[Documentação](https://docs.beelzebub.ai/pt):** configuração, protocolos, operações, integrações e receitas.
- **[Criação de plugins](https://docs.beelzebub.ai/pt/plugins/authoring):** crie extensões com o SDK público em Go. Os plugins são executados no mesmo processo; revise o código-fonte e fixe versões confiáveis.
- **[Contribuição](../../CONTRIBUTING.md):** contribua com código, exemplos ou documentação seguindo o [Código de Conduta](../../CODE_OF_CONDUCT.md). Relate vulnerabilidades de forma privada pelo [SECURITY.md](../../SECURITY.md).

Para o desenvolvimento, use a versão do Go declarada em [go.mod](../../go.mod), Git e Make. Compile com `make build`; execute `make test.unit`, `go vet ./...` e `make validate-all` antes de enviar alterações no runtime. O [fluxo de desenvolvimento](https://docs.beelzebub.ai/pt/contributing/development) cobre os testes de integração e suas dependências do Docker.

Agradecemos à [JetBrains](https://jb.gg/OpenSourceSupport) por apoiar o desenvolvimento com ferramentas por meio do seu programa de apoio a projetos open source.

Licenciado sob a [GNU General Public License v3.0](../../LICENSE).

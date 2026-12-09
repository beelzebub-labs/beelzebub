[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — framework di deception open source](../public/readme/cover.svg)

# Beelzebub

**Framework di deception open source.**

Distribuisci decoy realistici. Osserva il comportamento degli attaccanti. Trasforma le interazioni in evidenze di sicurezza.

**[Scopri Beelzebub Platform](https://beelzebub.ai/products/beelzebub-cloud/)** · [Documentazione](https://docs.beelzebub.ai/it) · [Avvio rapido](#per-iniziare)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub offre ai team di sicurezza un modo configurabile per studiare l'attività diretta verso servizi decoy. Definisci l'ambiente che l'attaccante si trova davanti, scegli come deve rispondere e registra l'interazione per l'analisi. Puoi eseguire il framework in autonomia oppure collegarlo a Beelzebub Platform.

## Perché Beelzebub

- **Distribuisci decoy adatti al tuo ambiente.** Definisci servizi, route e regole di risposta in YAML. Usa handler statici per un comportamento prevedibile oppure risposte generate da un LLM per interazioni adattive. Estendi il runtime con plugin Go attendibili quando ti serve un comportamento personalizzato.
- **Osserva cosa succede dopo il contatto.** Raccogli evidenze dalle interazioni con i decoy, tra cui comandi, dettagli delle richieste HTTP e contesto della sessione, a seconda del protocollo. Fornisci agli analisti una traccia dell'attività diretta verso il servizio a supporto delle indagini.
- **Porta le evidenze nel tuo flusso di lavoro.** Esamina i log in locale, pubblica eventi strutturati su RabbitMQ oppure abilita il reporting verso Beelzebub Platform. Abilita le metriche Prometheus con `core.prometheus.enabled: true` per monitorare l'attività del runtime; per impostazione predefinita il listener delle metriche è disabilitato e non occupa alcuna porta.

## Guardalo in azione

Guarda un decoy basato su LLM rispondere all'input di un attaccante. La demo mostra come le risposte generate possano sostenere un'interazione ben oltre un insieme fisso di handler di comandi.

![Demo di un decoy Beelzebub basato su LLM che risponde all'input di un attaccante](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## Come funziona

[![Le interazioni raggiungono i servizi decoy, ricevono risposte dal runtime di Beelzebub e producono eventi di sicurezza. La configurazione YAML alimenta il runtime dopo la validazione; i plugin Go vengono compilati nel runtime per estendere servizi e risposte. Gli eventi finiscono nei log, con reporting opzionale verso RabbitMQ o Platform, mentre Prometheus espone le metriche separatamente.](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

Definisci servizi e regole in YAML, valida la configurazione e avvia il runtime. I plugin Go attendibili vengono compilati nel runtime per estendere servizi e risposte. Ogni servizio gestisce le interazioni in ingresso ed emette evidenze attraverso l'output degli eventi configurato. Le risposte LLM richiedono un provider configurato; gli handler statici possono funzionare senza.

Il framework supporta **SSH, HTTP, TCP, TELNET e MCP**. I decoy MCP espongono tool esca che rendono osservabili le invocazioni sospette durante test controllati sugli agenti. Possono fornire evidenze di tentativi di prompt injection; non garantiscono il rilevamento di ogni tentativo.

Le opzioni di deployment comprendono un binario Go locale, Docker Compose e Kubernetes con Helm. Consulta la [guida all'architettura](https://docs.beelzebub.ai/it/concepts/architecture) per il comportamento del runtime e i limiti delle estensioni.

## Esplora i decoy

Parti da una delle **18 configurazioni di esempio** in [configurations/services](../../configurations/services). Apri un file YAML per esaminarne le regole e adattarlo al tuo ambiente.

| Categoria | Decoy di esempio |
| --- | --- |
| Accesso remoto | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress (fallback LLM)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [Metodi HTTP](../../configurations/services/http-methods-8081.yaml) · [Labirinto di directory Apache](../../configurations/services/http-maze-8888.yaml) |
| Database e cache | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| Servizi di rete | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| Agenti AI | [Tool esca MCP](../../configurations/services/mcp-8000.yaml) |

Gli esempi spaziano da banner e risposte selezionate fino a scambi interattivi. Gli esempi **LLM** richiedono un provider configurato; WordPress lo usa per la sua route catch-all. Verifica la mappatura delle porte del tuo deployment quando abiliti altri esempi.

## Per iniziare

Ti servono **Git, una shell e Docker Engine con Compose v2**. Usa un **host di laboratorio isolato** e autorizzato per tutti i listener configurati: l'installer avvia un insieme di servizi di esempio, incluse porte privilegiate. Su Linux può abilitare l'**host networking**; in questa modalità Docker non fornisce isolamento di rete.

Usa credenziali sintetiche e leggi la [guida alla sicurezza in produzione](https://docs.beelzebub.ai/it/operations/production-safety) prima di esporre servizi su Internet.

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

Il reporting verso Platform è facoltativo. Lascia vuoto il token di Platform quando ti viene richiesto per eseguire il framework in autonomia. Il runtime valida la propria configurazione prima di avviare i listener.

Prova il decoy HTTP predefinito ed esaminane i log:

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

Dovresti ricevere **`401 Unauthorized`** dall'esempio HTTP incluso sulla porta 8080. È la risposta configurata del decoy e conferma che il listener è raggiungibile. Se l'installer ha saltato una porta occupata, risolvi il conflitto prima di fare il test. Premi `Ctrl+C` per smettere di seguire i log.

Al termine, ferma il laboratorio:

```bash
docker compose down
```

Per una configurazione con un solo servizio o un altro metodo di deployment, segui la [guida all'installazione](https://docs.beelzebub.ai/it/getting-started/installation).

## Beelzebub Platform

Il framework open source è la base: distribuiscilo, gestiscilo ed estendilo in autonomia. **Beelzebub Platform** è il prodotto gestito per i team che devono coordinare la deception su più ambienti e collegare le evidenze del runtime a un flusso di lavoro di sicurezza più ampio.

Scopri le funzionalità di deployment, indagine e reporting della piattaforma e valuta come rispondono alle esigenze del tuo team.

**[Scopri Beelzebub Platform →](https://beelzebub.ai/products/beelzebub-cloud/)**

## Risorse e community

- **[Documentazione](https://docs.beelzebub.ai/it):** configurazione, protocolli, operatività, integrazioni e ricette.
- **[Sviluppo di plugin](https://docs.beelzebub.ai/it/plugins/authoring):** crea estensioni con l'SDK Go pubblico. I plugin vengono eseguiti in-process; esaminane il codice sorgente e blocca le versioni attendibili.
- **[Contribuire](../../CONTRIBUTING.md):** contribuisci con codice, esempi o documentazione nel rispetto del [Codice di condotta](../../CODE_OF_CONDUCT.md). Segnala le vulnerabilità in privato tramite [SECURITY.md](../../SECURITY.md).

Per lo sviluppo, usa la versione di Go dichiarata in [go.mod](../../go.mod), Git e Make. Compila con `make build`; esegui `make test.unit`, `go vet ./...` e `make validate-all` prima di proporre modifiche al runtime. Il [flusso di sviluppo](https://docs.beelzebub.ai/it/contributing/development) tratta i test di integrazione e le relative dipendenze Docker.

Grazie a [JetBrains](https://jb.gg/OpenSourceSupport) per il sostegno allo sviluppo con i propri strumenti attraverso il programma di supporto all'open source.

Rilasciato sotto licenza [GNU General Public License v3.0](../../LICENSE).

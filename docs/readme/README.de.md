[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — Open-Source-Deception-Framework](../public/readme/cover.svg)

# Beelzebub

**Open-Source-Deception-Framework.**

Realistische Decoys bereitstellen. Angreiferverhalten beobachten. Interaktionen in Sicherheitsnachweise verwandeln.

**[Beelzebub Platform entdecken](https://beelzebub.ai/products/beelzebub-cloud/)** · [Dokumentation](https://docs.beelzebub.ai/de) · [Schnellstart](#erste-schritte)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub bietet Sicherheitsteams eine konfigurierbare Möglichkeit, Aktivitäten zu untersuchen, die sich gegen Decoy-Dienste richten. Sie legen fest, welche Umgebung ein Angreifer vorfindet, wie sie reagiert, und zeichnen die Interaktion für die Untersuchung auf. Das Framework lässt sich eigenständig betreiben oder an Beelzebub Platform anbinden.

## Warum Beelzebub

- **Decoys bereitstellen, die zu Ihrer Umgebung passen.** Definieren Sie Dienste, Routen und Antwortregeln in YAML. Nutzen Sie statische Handler für vorhersagbares Verhalten oder LLM-gestützte Antworten für adaptive Interaktionen. Erweitern Sie die Runtime mit vertrauenswürdigen Go-Plugins, wenn Sie eigenes Verhalten benötigen.
- **Beobachten, was nach dem Erstkontakt geschieht.** Erfassen Sie Nachweise aus Decoy-Interaktionen, je nach Protokoll einschließlich Befehlen, Details der HTTP-Anfragen und Sitzungskontext. Analysten erhalten so eine Aufzeichnung der gegen den Dienst gerichteten Aktivität als Grundlage für ihre Untersuchung.
- **Nachweise in Ihren Workflow einbinden.** Werten Sie Logs lokal aus, veröffentlichen Sie strukturierte Events an RabbitMQ oder aktivieren Sie das Reporting an Beelzebub Platform. Aktivieren Sie Prometheus-Metriken mit `core.prometheus.enabled: true`, um die Aktivität der Runtime zu überwachen; standardmäßig ist der Metrik-Listener deaktiviert und bindet keinen Port.

## In Aktion erleben

Sehen Sie, wie ein LLM-gestützter Decoy auf Eingaben eines Angreifers reagiert. Die Demo zeigt, wie generierte Antworten eine Interaktion über einen festen Satz von Befehls-Handlern hinaus aufrechterhalten können.

![Demo eines LLM-gestützten Beelzebub-Decoys, der auf Eingaben eines Angreifers reagiert](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## So funktioniert es

[![Interaktionen erreichen Decoy-Dienste, erhalten Antworten von der Beelzebub-Runtime und erzeugen Sicherheits-Events. Die YAML-Konfiguration gelangt über die Validierung in die Runtime; Go-Plugins werden in die Runtime einkompiliert und erweitern Dienste und Antworten. Events gehen in Logs, optional mit Reporting an RabbitMQ oder Platform, während Prometheus Metriken getrennt bereitstellt.](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

Definieren Sie Dienste und Regeln in YAML, validieren Sie die Konfiguration und starten Sie die Runtime. Vertrauenswürdige Go-Plugins werden in die Runtime einkompiliert und erweitern Dienste und Antworten. Jeder Dienst verarbeitet eingehende Interaktionen und gibt Nachweise über die konfigurierte Event-Ausgabe aus. LLM-Antworten setzen einen konfigurierten Provider voraus; statische Handler kommen ohne aus.

Das Framework unterstützt **SSH, HTTP, TCP, TELNET und MCP**. MCP-Decoys stellen Köder-Tools bereit, die verdächtige Aufrufe bei kontrollierten Agententests beobachtbar machen. Sie können Hinweise auf Prompt-Injection-Versuche liefern; eine Erkennung jedes Versuchs garantieren sie nicht.

Zu den Bereitstellungsoptionen gehören ein lokales Go-Binary, Docker Compose und Kubernetes mit Helm. Das Laufzeitverhalten und die Grenzen der Erweiterbarkeit beschreibt der [Architekturleitfaden](https://docs.beelzebub.ai/de/concepts/architecture).

## Die Decoys erkunden

Beginnen Sie mit einer der **18 Beispielkonfigurationen** in [configurations/services](../../configurations/services). Öffnen Sie eine YAML-Datei, um ihre Regeln einzusehen und an Ihre Umgebung anzupassen.

| Kategorie | Beispiel-Decoys |
| --- | --- |
| Fernzugriff | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress (LLM-Fallback)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [HTTP-Methoden](../../configurations/services/http-methods-8081.yaml) · [Apache-Verzeichnislabyrinth](../../configurations/services/http-maze-8888.yaml) |
| Datenbanken & Caches | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| Netzwerkdienste | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| KI-Agenten | [MCP-Köder-Tools](../../configurations/services/mcp-8000.yaml) |

Die Beispiele reichen von Bannern und ausgewählten Antworten bis hin zu interaktiven Dialogen. **LLM**-Beispiele setzen einen konfigurierten Provider voraus; WordPress nutzt ihn für seine Catch-all-Route. Prüfen Sie die Port-Mappings Ihrer Bereitstellung, wenn Sie weitere Beispiele aktivieren.

## Erste Schritte

Sie benötigen **Git, eine Shell und Docker Engine mit Compose v2**. Verwenden Sie einen **isolierten Lab-Host**, auf dem alle konfigurierten Listener autorisiert sind: Der Installer startet ein Bündel von Beispieldiensten, darunter auch solche auf privilegierten Ports. Unter Linux kann er **Host-Networking** aktivieren; in diesem Modus bietet Docker keine Netzwerkisolation.

Verwenden Sie synthetische Zugangsdaten und lesen Sie den [Leitfaden zur Produktionssicherheit](https://docs.beelzebub.ai/de/operations/production-safety), bevor Sie Dienste im Internet exponieren.

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

Das Platform-Reporting ist optional. Lassen Sie das Platform-Token bei der Abfrage leer, um eigenständig zu arbeiten. Die Runtime validiert ihre Konfiguration, bevor sie Listener startet.

Testen Sie den standardmäßigen HTTP-Decoy und sehen Sie sich seine Logs an:

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

Das mitgelieferte HTTP-Beispiel auf Port 8080 antwortet mit **`401 Unauthorized`**. Das ist die konfigurierte Antwort des Decoys und bestätigt, dass der Listener erreichbar ist. Falls der Installer einen belegten Port übersprungen hat, beheben Sie den Konflikt vor dem Test. Mit `Ctrl+C` beenden Sie die Log-Ausgabe.

Stoppen Sie das Lab, wenn Sie fertig sind:

```bash
docker compose down
```

Für ein Setup mit nur einem Dienst oder eine andere Bereitstellungsmethode folgen Sie der [Installationsanleitung](https://docs.beelzebub.ai/de/getting-started/installation).

## Beelzebub Platform

Das Open-Source-Framework ist das Fundament: Sie können es eigenständig bereitstellen, betreiben und erweitern. **Beelzebub Platform** ist das verwaltete Produkt für Teams, die Deception über mehrere Umgebungen hinweg koordinieren und Nachweise aus der Runtime in einen umfassenderen Sicherheits-Workflow einbinden müssen.

Erkunden Sie die Funktionen der Plattform für Bereitstellung, Untersuchung und Reporting und prüfen Sie, wie sie zu den Anforderungen Ihres Teams passen.

**[Beelzebub Platform entdecken →](https://beelzebub.ai/products/beelzebub-cloud/)**

## Ressourcen und Community

- **[Dokumentation](https://docs.beelzebub.ai/de):** Konfiguration, Protokolle, Betrieb, Integrationen und Rezepte.
- **[Plugin-Entwicklung](https://docs.beelzebub.ai/de/plugins/authoring):** Erstellen Sie Erweiterungen mit dem öffentlichen Go-SDK. Plugins laufen im selben Prozess; prüfen Sie ihren Quellcode und pinnen Sie vertrauenswürdige Versionen.
- **[Mitwirken](../../CONTRIBUTING.md):** Tragen Sie Code, Beispiele oder Dokumentation gemäß dem [Verhaltenskodex](../../CODE_OF_CONDUCT.md) bei. Melden Sie Schwachstellen vertraulich über [SECURITY.md](../../SECURITY.md).

Für die Entwicklung benötigen Sie die in [go.mod](../../go.mod) deklarierte Go-Version sowie Git und Make. Bauen Sie mit `make build`; führen Sie `make test.unit`, `go vet ./...` und `make validate-all` aus, bevor Sie Änderungen an der Runtime einreichen. Der [Entwicklungs-Workflow](https://docs.beelzebub.ai/de/contributing/development) behandelt Integrationstests und ihre Docker-Abhängigkeiten.

Vielen Dank an [JetBrains](https://jb.gg/OpenSourceSupport) für die Unterstützung der Entwicklung mit Tools im Rahmen des Open-Source-Förderprogramms.

Lizenziert unter der [GNU General Public License v3.0](../../LICENSE).

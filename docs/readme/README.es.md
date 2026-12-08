[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — framework de engaño de código abierto](../public/readme/cover.svg)

# Beelzebub

**Framework de engaño de código abierto.**

Despliega señuelos realistas. Observa el comportamiento de los atacantes. Convierte las interacciones en evidencia de seguridad.

**[Explora Beelzebub Platform](https://beelzebub.ai/products/beelzebub-cloud/)** · [Documentación](https://docs.beelzebub.ai/es) · [Inicio rápido](#primeros-pasos)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub ofrece a los equipos de seguridad una forma configurable de estudiar la actividad dirigida a servicios señuelo. Define el entorno que encuentra el atacante, elige cómo responde y captura la interacción para su investigación. Ejecuta el framework de forma independiente o conéctalo a Beelzebub Platform.

## Por qué Beelzebub

- **Despliega señuelos que encajen en tu entorno.** Define servicios, rutas y reglas de respuesta en YAML. Usa handlers estáticos para un comportamiento predecible o respuestas generadas por LLM para interacciones adaptativas. Amplía el runtime con plugins de Go de confianza cuando necesites un comportamiento personalizado.
- **Observa lo que ocurre después del contacto.** Captura evidencia de las interacciones con los señuelos, incluidos comandos, detalles de las solicitudes HTTP y contexto de sesión, según el protocolo. Proporciona a los analistas un registro de la actividad dirigida al servicio para respaldar la investigación.
- **Lleva la evidencia a tu flujo de trabajo.** Inspecciona los registros en local, publica eventos estructurados en RabbitMQ o habilita el envío de informes a Beelzebub Platform. Habilita las métricas de Prometheus con `core.prometheus.enabled: true` para monitorizar la actividad del runtime; de forma predeterminada, el listener de métricas está deshabilitado y no abre ningún puerto.

## Míralo en acción

Observa cómo un señuelo basado en LLM responde a la entrada de un atacante. La demostración ilustra cómo las respuestas generadas pueden sostener una interacción más allá de un conjunto fijo de handlers de comandos.

![Demostración de un señuelo de Beelzebub basado en LLM que responde a la entrada de un atacante](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## Cómo funciona

[![Las interacciones llegan a los servicios señuelo, reciben respuestas del runtime de Beelzebub y producen eventos de seguridad. La configuración YAML alimenta el runtime tras pasar por la validación; los plugins de Go se compilan dentro del runtime para ampliar los servicios y las respuestas. Los eventos se envían a los registros, con envío opcional a RabbitMQ o a Platform, mientras que Prometheus expone las métricas por separado.](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

Define los servicios y las reglas en YAML, valida la configuración e inicia el runtime. Los plugins de Go de confianza se compilan dentro del runtime para ampliar los servicios y las respuestas. Cada servicio gestiona las interacciones entrantes y emite evidencia a través de la salida de eventos configurada. Las respuestas de LLM requieren un proveedor configurado; los handlers estáticos pueden ejecutarse sin él.

El framework es compatible con **SSH, HTTP, TCP, TELNET y MCP**. Los señuelos MCP exponen herramientas cebo que hacen observables las invocaciones sospechosas durante pruebas controladas de agentes. Pueden aportar evidencia de intentos de inyección de prompts; no garantizan la detección de todos los intentos.

Las opciones de despliegue incluyen un binario local de Go, Docker Compose y Kubernetes con Helm. Consulta la [guía de arquitectura](https://docs.beelzebub.ai/es/concepts/architecture) para conocer el comportamiento del runtime y los límites de extensión.

## Explora los señuelos

Empieza con una de las **18 configuraciones de ejemplo** de [configurations/services](../../configurations/services). Abre un archivo YAML para inspeccionar sus reglas y adaptarlo a tu entorno.

| Categoría | Señuelos de ejemplo |
| --- | --- |
| Acceso remoto | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Web | [WordPress (LLM como respaldo)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [Métodos HTTP](../../configurations/services/http-methods-8081.yaml) · [Laberinto de directorios de Apache](../../configurations/services/http-maze-8888.yaml) |
| Bases de datos y cachés | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| Servicios de red | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| Agentes de IA | [Herramientas cebo MCP](../../configurations/services/mcp-8000.yaml) |

Los ejemplos abarcan desde banners y respuestas seleccionadas hasta intercambios interactivos. Los ejemplos marcados con **LLM** requieren un proveedor configurado; WordPress lo usa para su ruta comodín. Revisa las asignaciones de puertos de tu despliegue al habilitar ejemplos adicionales.

## Primeros pasos

Necesitas **Git, un shell y Docker Engine con Compose v2**. Usa un **host de laboratorio aislado** con autorización para todos los listeners configurados: el instalador inicia un conjunto de servicios de ejemplo que incluye puertos privilegiados. En Linux puede habilitar la **red del host**; en ese modo, Docker no proporciona aislamiento de red.

Usa credenciales sintéticas y revisa la [guía de seguridad en producción](https://docs.beelzebub.ai/es/operations/production-safety) antes de exponer servicios a internet.

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

El envío de informes a Platform es opcional. Deja en blanco el token de Platform cuando se te solicite para ejecutar el framework de forma independiente. El runtime valida su configuración antes de iniciar los listeners.

Prueba el señuelo HTTP predeterminado e inspecciona sus registros:

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

El ejemplo HTTP incluido debería responder **`401 Unauthorized`** en el puerto 8080. Es la respuesta configurada del señuelo y confirma que el listener es accesible. Si el instalador omitió un puerto ocupado, resuelve el conflicto antes de hacer la prueba. Pulsa `Ctrl+C` para dejar de seguir los registros.

Detén el laboratorio cuando termines:

```bash
docker compose down
```

Para una configuración con un único servicio u otro método de despliegue, sigue la [guía de instalación](https://docs.beelzebub.ai/es/getting-started/installation).

## Beelzebub Platform

El framework de código abierto es la base: despliégalo, opéralo y amplíalo de forma independiente. **Beelzebub Platform** es el producto gestionado para los equipos que necesitan coordinar el engaño entre entornos y conectar la evidencia del runtime con un flujo de trabajo de seguridad más amplio.

Explora las capacidades de despliegue, investigación y generación de informes de la plataforma y comprueba cómo se ajustan a los requisitos de tu equipo.

**[Explora Beelzebub Platform →](https://beelzebub.ai/products/beelzebub-cloud/)**

## Recursos y comunidad

- **[Documentación](https://docs.beelzebub.ai/es):** configuración, protocolos, operaciones, integraciones y recetas.
- **[Desarrollo de plugins](https://docs.beelzebub.ai/es/plugins/authoring):** crea extensiones con el SDK público de Go. Los plugins se ejecutan dentro del mismo proceso; revisa su código fuente y fija versiones de confianza.
- **[Contribuir](../../CONTRIBUTING.md):** aporta código, ejemplos o documentación conforme al [Código de conducta](../../CODE_OF_CONDUCT.md). Informa de las vulnerabilidades de forma privada a través de [SECURITY.md](../../SECURITY.md).

Para el desarrollo, usa la versión de Go declarada en [go.mod](../../go.mod), Git y Make. Compila con `make build`; ejecuta `make test.unit`, `go vet ./...` y `make validate-all` antes de enviar cambios en el runtime. El [flujo de trabajo de desarrollo](https://docs.beelzebub.ai/es/contributing/development) cubre las pruebas de integración y sus dependencias de Docker.

Gracias a [JetBrains](https://jb.gg/OpenSourceSupport) por apoyar el desarrollo con herramientas a través de su programa de apoyo al código abierto.

Distribuido bajo la [GNU General Public License v3.0](../../LICENSE).

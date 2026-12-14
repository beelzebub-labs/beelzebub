[English](../../README.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [Italiano](README.it.md) · [Español](README.es.md) · [Português](README.pt-BR.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [한국어](README.ko.md)

![Beelzebub — open-source-фреймворк для deception](../public/readme/cover.svg)

# Beelzebub

**Open-source-фреймворк для deception.**

Разворачивайте реалистичные ловушки. Наблюдайте за поведением атакующих. Превращайте взаимодействия в доказательную базу для службы безопасности.

**[Познакомиться с Beelzebub Platform](https://beelzebub.ai/products/beelzebub-cloud/)** · [Документация](https://docs.beelzebub.ai/ru) · [Быстрый старт](#начало-работы)

[![CI](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml/badge.svg)](https://github.com/beelzebub-labs/beelzebub/actions/workflows/main.yml)
[![Coverage](https://codecov.io/gh/beelzebub-labs/beelzebub/graph/badge.svg?token=8XTK7D4WHE)](https://codecov.io/gh/beelzebub-labs/beelzebub)
[![License: GPL v3](https://img.shields.io/badge/License-GPL_v3-6930c3.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/beelzebub-labs/beelzebub/v3.svg)](https://pkg.go.dev/github.com/beelzebub-labs/beelzebub/v3)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Beelzebub даёт командам безопасности настраиваемый инструмент для изучения активности, направленной на сервисы-ловушки. Опишите окружение, с которым столкнётся атакующий, выберите, как оно будет отвечать, и фиксируйте взаимодействие для последующего расследования. Фреймворк можно использовать автономно или подключить к Beelzebub Platform.

## Почему Beelzebub

- **Разворачивайте ловушки под своё окружение.** Описывайте сервисы, маршруты и правила ответов в YAML. Используйте статические обработчики для предсказуемого поведения или ответы на базе LLM для адаптивного взаимодействия. Расширяйте runtime доверенными Go-плагинами, когда нужно нестандартное поведение.
- **Наблюдайте за тем, что происходит после контакта.** Собирайте свидетельства взаимодействий с ловушками: команды, детали HTTP-запросов и контекст сессии — в зависимости от протокола. Аналитики получают запись активности, направленной на сервис, которая помогает в расследовании.
- **Встраивайте свидетельства в свои процессы.** Просматривайте логи локально, публикуйте структурированные события в RabbitMQ или включите отправку отчётов в Beelzebub Platform. Чтобы отслеживать работу runtime, включите метрики Prometheus параметром `core.prometheus.enabled: true`; по умолчанию listener метрик отключён и не занимает порт.

## Как это выглядит

Посмотрите, как ловушка на базе LLM отвечает на ввод атакующего. Демо показывает, как сгенерированные ответы позволяют поддерживать взаимодействие за пределами фиксированного набора обработчиков команд.

![Демо: ловушка Beelzebub на базе LLM отвечает на ввод атакующего](https://github.com/user-attachments/assets/4dbb9a67-6c12-49c5-82ac-9b3e340406ca)

## Как это работает

[![Взаимодействия поступают в сервисы-ловушки, получают ответы от runtime Beelzebub и порождают события безопасности. YAML-конфигурация попадает в runtime после валидации; Go-плагины компилируются в runtime и расширяют сервисы и ответы. События записываются в логи и при необходимости отправляются в RabbitMQ или Platform, а Prometheus отдельно предоставляет метрики.](../public/readme/how-it-works.svg)](../public/readme/how-it-works.svg)

Опишите сервисы и правила в YAML, проверьте конфигурацию и запустите runtime. Доверенные Go-плагины компилируются в runtime и расширяют сервисы и ответы. Каждый сервис обрабатывает входящие взаимодействия и передаёт свидетельства в настроенный канал вывода событий. Для ответов LLM требуется настроенный провайдер; статические обработчики работают и без него.

Фреймворк поддерживает **SSH, HTTP, TCP, TELNET и MCP**. MCP-ловушки предоставляют инструменты-приманки, благодаря которым подозрительные вызовы становятся наблюдаемыми при контролируемом тестировании агентов. Они могут дать свидетельства попыток prompt injection, но не гарантируют обнаружения каждой такой попытки.

Варианты развёртывания: локальный бинарный файл Go, Docker Compose и Kubernetes с Helm. Поведение runtime и границы расширяемости описаны в [руководстве по архитектуре](https://docs.beelzebub.ai/ru/concepts/architecture).

## Обзор ловушек

Начните с одного из **18 примеров конфигураций** в [configurations/services](../../configurations/services). Откройте YAML-файл, изучите его правила и адаптируйте под своё окружение.

| Категория | Примеры ловушек |
| --- | --- |
| Удалённый доступ | [SSH](../../configurations/services/ssh-22.yaml) · [SSH (LLM)](../../configurations/services/ssh-2222.yaml) · [TELNET](../../configurations/services/telnet-23.yaml) · [RDP](../../configurations/services/tcp-3389-rdp.yaml) · [VNC](../../configurations/services/tcp-5900-vnc.yaml) |
| Веб | [WordPress (LLM как fallback)](../../configurations/services/http-80.yaml) · [HTTP 401](../../configurations/services/http-8080.yaml) · [HTTP-методы](../../configurations/services/http-methods-8081.yaml) · [Лабиринт каталогов Apache](../../configurations/services/http-maze-8888.yaml) |
| Базы данных и кэши | [MySQL](../../configurations/services/tcp-3306.yaml) · [PostgreSQL (LLM)](../../configurations/services/tcp-5432-postgresql-llm.yaml) · [SQL Server](../../configurations/services/tcp-1433-mssql.yaml) · [Redis](../../configurations/services/tcp-6379-redis.yaml) · [Memcached](../../configurations/services/tcp-11211-memcached.yaml) |
| Сетевые сервисы | [SMB](../../configurations/services/tcp-445-smb.yaml) · [LDAP](../../configurations/services/tcp-389-ldap.yaml) |
| IoT | [MQTT](../../configurations/services/tcp-1883-mqtt.yaml) |
| ИИ-агенты | [Инструменты-приманки MCP](../../configurations/services/mcp-8000.yaml) |

Примеры охватывают диапазон от баннеров и отдельных ответов до интерактивных диалогов. Примерам с пометкой **LLM** нужен настроенный провайдер; WordPress использует его для catch-all-маршрута. Включая дополнительные примеры, проверьте проброс портов в своём развёртывании.

## Начало работы

Вам понадобятся **Git, командная оболочка и Docker Engine с Compose v2**. Используйте **изолированный лабораторный хост**, на котором разрешён запуск всех настроенных listener-ов: установщик запускает набор примеров сервисов, в том числе на привилегированных портах. В Linux он может включить **host networking**; в этом режиме Docker не обеспечивает сетевую изоляцию.

Используйте синтетические учётные данные и изучите [руководство по безопасной эксплуатации в production](https://docs.beelzebub.ai/ru/operations/production-safety), прежде чем открывать сервисы для доступа из интернета.

```bash
git clone https://github.com/beelzebub-labs/beelzebub.git
cd beelzebub
./install.sh --docker
```

Отправка отчётов в Platform необязательна. Чтобы работать автономно, оставьте токен Platform пустым, когда установщик его запросит. Перед запуском listener-ов runtime проверяет свою конфигурацию.

Проверьте HTTP-ловушку по умолчанию и посмотрите её логи:

```bash
curl -i http://localhost:8080/
docker compose logs -f beelzebub
```

Поставляемый в комплекте HTTP-пример на порту 8080 должен вернуть **`401 Unauthorized`**. Это настроенный ответ ловушки, подтверждающий, что listener доступен. Если установщик пропустил занятый порт, устраните конфликт перед тестированием. Нажмите `Ctrl+C`, чтобы прекратить просмотр логов.

По завершении остановите лабораторный стенд:

```bash
docker compose down
```

Чтобы запустить единственный сервис или выбрать другой способ развёртывания, следуйте [руководству по установке](https://docs.beelzebub.ai/ru/getting-started/installation).

## Beelzebub Platform

Open-source-фреймворк — это основа: разворачивайте, эксплуатируйте и расширяйте его самостоятельно. **Beelzebub Platform** — управляемый продукт для команд, которым нужно координировать deception в разных окружениях и связывать свидетельства из runtime с более широкими процессами обеспечения безопасности.

Изучите возможности платформы по развёртыванию, расследованию и отчётности и оцените, насколько они отвечают требованиям вашей команды.

**[Познакомиться с Beelzebub Platform →](https://beelzebub.ai/products/beelzebub-cloud/)**

## Ресурсы и сообщество

- **[Документация](https://docs.beelzebub.ai/ru):** конфигурация, протоколы, эксплуатация, интеграции и рецепты.
- **[Разработка плагинов](https://docs.beelzebub.ai/ru/plugins/authoring):** создавайте расширения с помощью публичного Go SDK. Плагины выполняются внутри процесса; проверяйте их исходный код и фиксируйте доверенные версии.
- **[Участие в разработке](../../CONTRIBUTING.md):** вносите вклад в код, примеры или документацию, соблюдая [Кодекс поведения](../../CODE_OF_CONDUCT.md). Об уязвимостях сообщайте конфиденциально через [SECURITY.md](../../SECURITY.md).

Для разработки используйте версию Go, указанную в [go.mod](../../go.mod), а также Git и Make. Сборка выполняется командой `make build`; перед отправкой изменений в runtime запустите `make test.unit`, `go vet ./...` и `make validate-all`. Интеграционные тесты и их зависимости от Docker описаны в разделе о [процессе разработки](https://docs.beelzebub.ai/ru/contributing/development).

Спасибо [JetBrains](https://jb.gg/OpenSourceSupport) за поддержку разработки инструментами в рамках программы поддержки open-source-проектов.

Распространяется по лицензии [GNU General Public License v3.0](../../LICENSE).

<div align="center">

# Zapretify for OpenWrt

**Лёгкий демон обхода блокировок для домашнего роутера**

### Telegram-прокси для всей локальной сети + десинхронизация DPI через `nfqws`

[![Version](https://img.shields.io/badge/Version-0.0.7-00C853?style=flat)](#статус-007)
[![OpenWrt](https://img.shields.io/badge/OpenWrt-24.10-blue?style=flat&logo=openwrt)](#требования)
[![Architecture](https://img.shields.io/badge/Architecture-ARM64-orange?style=flat)](#сборка-из-исходников)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

*Отдельная версия Zapretify без графического интерфейса: минимум зависимостей, статический бинарник, терминальное меню и управление через переменные окружения.*

[Концепция](#концепция) • [Возможности](#возможности) • [Установка](#установка-и-запуск) • [Интерфейс](#терминальный-интерфейс) • [Telegram](#подключение-telegram) • [Сборка](#сборка-из-исходников) • [Roadmap](#roadmap) • [Первоисточники](#первоисточники-и-лицензии)

</div>

---

## О концепции

Основной **Zapretify** объединяет обход DPI и Telegram WebSocket-прокси на компьютере. Версия **Zapretify for OpenWrt** переносит эти два ядра на роутер, чтобы подключённым к нему устройствам не требовалось запускать отдельное приложение.

В отличие от обычного MTProto-прокси, встроенный `tg-ws-proxy` инкапсулирует трафик Telegram в защищённый WebSocket over TLS через Cloudflare. Если провайдер блокирует и этот маршрут, отдельный движок `nfqws` выполняет десинхронизацию DPI для нужных HTTPS-соединений.

## Статус 0.0.7

> **Ранняя тестовая версия.** Реализованы Telegram-прокси с доступом из LAN, узкий DPI-обход Cloudflare endpoint для Telegram и полноэкранный терминальный интерфейс для управления демоном. Полноценные списки YouTube/Discord, UCI, procd и автоматическое обновление баз появятся в следующих итерациях.

## Возможности

- **Telegram на устройствах в LAN:** телефон или компьютер подключается к MTProto-прокси на адресе роутера.
- **WebSocket over TLS:** используется обвязка `tg-ws-proxy`, а не простой SOCKS5 или открытый MTProto-форвардер.
- **Отдельный DPI-движок:** встроенный оркестратор запускает оригинальный `nfqws` из `zapret` и применяет стратегию `fake`.
- **Терминальное управление:** статус демона и DPI, запуск, остановка, перезапуск, проверка Cloudflare, журнал и настройки доступны по команде `zapretify`.
- **Минимальная зона перехвата:** в NFQUEUE отправляются только первые пакеты TCP/443 к разрешённым Cloudflare-адресам Telegram; весь остальной трафик не затрагивается.
- **Изолированные правила:** используется отдельная nftables-таблица `inet zapretify`; правила `fw4` и сторонних сервисов не перезаписываются.
- **Чистая остановка:** при завершении демон останавливает `nfqws` и удаляет только свою таблицу.
- **Маленький размер:** статический ARM64-бинарник версии 0.0.7 занимает около **5,13 МиБ**, `nfqws` — около **123 КиБ**. Точный размер зависит от сборки.
- **Без GUI и тяжёлых библиотек:** нет WebView, Lua-интерфейса, Python, `sing-box` или отдельного веб-сервера. Терминальный UI встроен в тот же бинарник.

## Как это работает

```mermaid
graph LR
    Phone["Telegram на телефоне"] -->|"MTProto через LAN"| Daemon["Zapretify на роутере"]
    Daemon -->|"WebSocket over TLS"| CF["Cloudflare endpoint"]
    CF --> TG["Дата-центры Telegram"]
    Daemon --> NFQWS["nfqws + NFQUEUE"]
    NFQWS -->|"DPI-desync для TCP/443 к Cloudflare"| CF
```

DPI-модуль создаёт ограниченный hostlist для Cloudflare endpoint, разрешает только необходимые IPv4-адреса и запускает `nfqws` со стратегией:

```text
--dpi-desync=fake
--dpi-desync-repeats=6
--dpi-desync-fake-tls-mod=rnd,dupsid,sni=www.google.com
--dpi-desync-fooling=ts
```

## Требования

- роутер **ARM64**; текущая цель тестирования — **Cudy WR3000**;
- **OpenWrt 24.10** с `nftables`;
- пакеты ядра `kmod-nft-queue` и `kmod-nfnetlink-queue`;
- root-доступ по SSH;
- около **5,25 МиБ** для двух бинарников плюс свободная оперативная память для их работы.

Для временного теста файлы можно разместить в `/tmp` (tmpfs). Они исчезнут после перезагрузки и будут занимать оперативную, а не flash-память.

## Установка и запуск

Установите NFQUEUE-модули, если их ещё нет:

```sh
opkg update
opkg install kmod-nft-queue
```

Загрузите демон и `nfqws` на роутер, затем создайте `/tmp/zapretify-openwrt.env`:

```sh
ZAPRETIFY_LISTEN_ADDR=192.168.2.1
ZAPRETIFY_PORT=1443
ZAPRETIFY_SECRET=замените_на_32_шестнадцатеричных_символа
ZAPRETIFY_LOG=/tmp/zapretify-openwrt.log
ZAPRETIFY_DPI=1
ZAPRETIFY_NFQWS=/tmp/zapretify-nfqws
ZAPRETIFY_DPI_HOSTLIST=/tmp/zapretify-hosts.txt
ZAPRETIFY_DPI_QUEUE=200
ZAPRETIFY_CF_IPV4=104.21.80.254
```

`ZAPRETIFY_LISTEN_ADDR` должен быть LAN-адресом именно вашего роутера. Не открывайте порт прокси в WAN-firewall: сервис предназначен только для доверенной домашней сети.

`ZAPRETIFY_CF_IPV4` нужен только если провайдер блокирует часть адресов Cloudflare. Он меняет TCP-адрес подключения, но сохраняет исходные домен, HTTP Host и TLS SNI. Если переменная не задана, используется обычное DNS-разрешение.

Запуск для временного теста:

```sh
chmod 700 /tmp/zapretify-openwrt /tmp/zapretify-nfqws
chmod 600 /tmp/zapretify-openwrt.env
set -a
. /tmp/zapretify-openwrt.env
set +a
/tmp/zapretify-openwrt </dev/null >/tmp/zapretify-openwrt-console.log 2>&1 &
```

Проверка правил и маршрута:

```sh
nft list table inet zapretify
zapretify
```

В терминальном меню выберите **«Проверить Cloudflare»**. HTTP-ответ вроде `400`, `404` или `426` означает, что TLS и HTTP уже проходят; признак проблемы — `Connection timed out`.

## Терминальный интерфейс

Создайте символическую ссылку, не копируя бинарник второй раз:

```sh
sh scripts/install-alias.sh /tmp/zapretify-openwrt
# /usr/bin/zapretify -> /tmp/zapretify-openwrt
```

Теперь по SSH достаточно выполнить:

```sh
zapretify
```

Меню показывает состояние демона, `nfqws`, адрес Telegram-прокси, активную стратегию и Cloudflare IP. В нём можно запускать, останавливать и перезапускать Zapretify, проверять соединение с Cloudflare, читать журнал и изменять параметры `.env`.

| Клавиша | Действие |
|---|---|
| `↑` / `↓`, `J` / `K` | Навигация по меню |
| `Enter` | Выбрать пункт или подтвердить действие |
| `R` | Обновить состояние |
| `Q` | Вернуться назад или выйти |

Интерфейс использует только ANSI и стандартную библиотеку Go: дополнительные terminal-библиотеки не требуются. Конфигурация сохраняется атомарно с правами `0600`. Прямой запуск `/tmp/zapretify-openwrt` без аргументов по-прежнему используется для демона; `/tmp/zapretify-openwrt ui` принудительно открывает меню.

## Подключение Telegram

В настройках прокси Telegram укажите:

| Параметр | Значение |
|---|---|
| **Server** | LAN-адрес роутера, например `192.168.2.1` |
| **Port** | `1443` |
| **Secret** | Значение `ZAPRETIFY_SECRET` |

Телефон должен быть подключён к этой же домашней сети. Секрет нельзя публиковать в репозитории, журнале или скриншотах.

## Переменные окружения

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `ZAPRETIFY_LISTEN_ADDR` | `0.0.0.0` | Адрес прослушивания; для LAN лучше указать адрес роутера |
| `ZAPRETIFY_PORT` | `1443` | Порт MTProto-прокси |
| `ZAPRETIFY_SECRET` | — | Обязательный секрет: 32 hex-символа, допускается префикс `dd` или `ee` |
| `ZAPRETIFY_LOG` | — | Путь к журналу; без него сообщения остаются в stdout/stderr |
| `ZAPRETIFY_DPI` | выключено | `1`, `true`, `yes` или `on` включает `nfqws` |
| `ZAPRETIFY_NFQWS` | `/tmp/zapretify-nfqws` | Путь к исполняемому `nfqws` |
| `ZAPRETIFY_DPI_HOSTLIST` | `/tmp/zapretify-hosts.txt` | Временный hostlist для Cloudflare |
| `ZAPRETIFY_DPI_QUEUE` | `200` | Номер NFQUEUE |
| `ZAPRETIFY_CF_IPV4` | DNS | Опциональный фиксированный IPv4 Cloudflare только для встроенного CF-прокси |

## Сборка из исходников

Требуется **Go 1.26+**. Кросс-компиляция не требует C-toolchain:

```sh
make test
make build
```

Результат:

```text
dist/zapretify-openwrt-v0.0.7-linux-arm64
```

Оригинальный движок загружается отдельно. Скрипт проверяет SHA-256 и архива, и извлечённого `nfqws`:

```sh
sh scripts/fetch-engine.sh
# .engine/nfqws-linux-arm64
```

Зафиксированные версия и хеши находятся в `engine.lock`.

## Roadmap

- [x] **0.0.1:** Telegram WebSocket-прокси, LAN listener, конфигурация через окружение.
- [x] **0.0.2:** первая интеграция `nfqws` и увеличенный пул соединений.
- [x] **0.0.3:** исправленный fwmark и запуск без `nohup`.
- [x] **0.0.4:** рабочая стратегия `fake` с SNI `www.google.com`.
- [x] **0.0.5:** опциональный фиксированный Cloudflare IPv4 для провайдеров, блокирующих часть CDN.
- [x] **0.0.6:** полноэкранный терминальный интерфейс и команда `zapretify` без второй копии бинарника.
- [x] **0.0.7:** публичная документация без раскрытия используемого Cloudflare endpoint.
- [ ] Автоматическая проверка нескольких Cloudflare IP вместо ручного `ZAPRETIFY_CF_IPV4`.
- [ ] Полноценные списки YouTube, Discord и пользовательских доменов.
- [ ] Выбор стратегий и диагностика маршрута прямо на роутере.
- [ ] UCI-конфигурация и служба `procd` с автозапуском.
- [ ] Опциональный LuCI-интерфейс, не включённый в минимальную сборку.
- [ ] Безопасные обновления списков и стратегий с контрольными суммами.
- [ ] Оптимизация постоянной установки во flash без хранения дублей файлов.

## Первоисточники и лицензии

1. **[selfdestroyer/Zapretify](https://github.com/selfdestroyer/Zapretify)** — основная концепция, Telegram-прокси и стратегии интеграции.
2. **[Flowseal/tg-ws-proxy](https://github.com/Flowseal/tg-ws-proxy)** — концепция и реализация MTProto через WebSocket over TLS и Cloudflare.
3. **[bol-van/zapret](https://github.com/bol-van/zapret)** — оригинальный движок `nfqws`; проект загружает официальный ARM64-бинарник и проверяет его SHA-256.
4. **[Flowseal/zapret-discord-youtube](https://github.com/Flowseal/zapret-discord-youtube)** — источник профиля стратегии FAKE TLS AUTO ALT3, адаптированного для первой OpenWrt-итерации.

Лицензия Zapretify for OpenWrt — **[MIT](LICENSE)**. Сторонние компоненты распространяются по собственным лицензиям их авторов.

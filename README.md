# KinoPub MCP

[![CI](https://github.com/set-night/kinopub-mcp/actions/workflows/ci.yml/badge.svg)](https://github.com/set-night/kinopub-mcp/actions/workflows/ci.yml)
[![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

Локальный MCP-сервер для [KinoPub (kino.watch)](https://kino.watch/). Codex и Claude могут читать историю просмотров, считать статистику, находить фильмы и сериалы и управлять папками закладок.

| Возможность | Пример запроса |
| --- | --- |
| История и статистика | «Сколько разных фильмов и сериалов я смотрел в этом месяце?» |
| Поиск и ссылки | «Найди „Интерстеллар“ и дай ссылку на KinoPub». |
| Метаданные по ссылке | «Кто режиссёр и какие жанры указаны в карточке этого фильма?» |
| Папки закладок | «Создай папку „На выходные“ и добавь туда „Интерстеллар“». |

## Установка

Понадобятся Go 1.25+ и аккаунт KinoPub.

```sh
git clone https://github.com/set-night/kinopub-mcp.git
cd kinopub-mcp
go build -o kinopub-mcp .
```

### Вход в KinoPub

Для входа понадобится Chrome или Chromium. Запустите:

```sh
./kinopub-mcp login
```

В открывшемся окне войдите на kino.watch своим логином и паролем и подтвердите 2FA, если сайт попросит. MCP проверит доступ к истории и сохранит сессию локально. OAuth-данные для этого способа не требуются. Если браузер установлен в нестандартном месте, передайте путь к нему через `KINOPUB_BROWSER`.

Сессия хранится в каталоге пользователя (на Linux обычно `~/.config/kinopub-mcp/session.json`). Если сайт завершит сессию, запустите `login` снова. Проверить доступ можно командой `./kinopub-mcp check` или инструментом MCP `check_connection`.

<details>
<summary>Вход без браузера</summary>

- `./kinopub-mcp login --oauth` — вход по коду устройства со своими `client_id` и `client_secret`. Подробности в [документации KinoPub API](https://kinoapi.com/authentication.html).
- `./kinopub-mcp login --token` — проверить и сохранить готовый API-токен.

Для автоматизации можно передать OAuth-данные через `KINOPUB_CLIENT_ID` и `KINOPUB_CLIENT_SECRET`, а готовый токен через `KINOPUB_ACCESS_TOKEN`.

</details>

### Подключение

**Codex**

```sh
codex mcp add kinopub -- "$(pwd)/kinopub-mcp"
```

**Claude Code**

```sh
claude mcp add --scope user --transport stdio kinopub -- "$(pwd)/kinopub-mcp"
```

**Claude Desktop**

Добавьте запись в `mcpServers` в `claude_desktop_config.json` и перезапустите приложение.

```json
{
  "mcpServers": {
    "kinopub": {
      "command": "/абсолютный/путь/к/kinopub-mcp"
    }
  }
}
```

## Как считаются просмотры

`get_watch_stats` считает уникальные тайтлы и записи по фильмам и эпизодам. Границы периода применяются к дате последнего просмотра каждой записи (`last_seen`). По умолчанию сервер читает до пяти страниц по 50 записей. Если `scan_complete` равно `false`, итог охватывает только прочитанные страницы. Для отдельных записей с позицией воспроизведения используйте `get_watch_history`.

## Разработка

```sh
go vet ./...
go test -race ./...
```

В CI тесты используют локальный тестовый HTTP-сервер и запускаются без аккаунта KinoPub. Контракты методов сверены с [KinoPub API](https://kinoapi.com/), [kinopub-gui](https://github.com/ZioSHik/kinopub-gui) и [Puber](https://github.com/rovkinmax/Puber). Лицензия [MIT](LICENSE).

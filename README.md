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

Получите свои OAuth `client_id` и `client_secret` по инструкции [KinoPub API](https://kinoapi.com/authentication.html). Передайте их через переменные окружения и запустите вход.

```sh
printf 'Client ID: '
read -r KINOPUB_CLIENT_ID
printf 'Client secret: '
read -rs KINOPUB_CLIENT_SECRET
printf '\n'
KINOPUB_CLIENT_ID="$KINOPUB_CLIENT_ID" KINOPUB_CLIENT_SECRET="$KINOPUB_CLIENT_SECRET" ./kinopub-mcp login
unset KINOPUB_CLIENT_ID KINOPUB_CLIENT_SECRET
```

Откройте адрес из терминала и подтвердите код устройства. Сервер сохраняет сессию в каталоге конфигурации пользователя (на Linux обычно `~/.config/kinopub-mcp/session.json`) и обновляет токены автоматически. Файл содержит OAuth-данные и токены.

Если у вас уже есть access token, передайте `KINOPUB_ACCESS_TOKEN` в окружение процесса MCP. В Codex добавьте `env_vars = ["KINOPUB_ACCESS_TOKEN"]` в секцию `[mcp_servers.kinopub]` файла `config.toml`. Такой токен имеет приоритет перед сохранённой сессией и требует ручной замены по истечении срока действия.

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

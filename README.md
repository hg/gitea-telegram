English version is [below](#english).

# Уведомления Gitea / Forgejo в Telegram

Встроенный в Gitea/Forgejo отправщик уведомлений работает либо только на самом
сайте, либо шлёт их на почту.

Эта прослойка позволяет пересылать уведомления вам в Telegram.

## Фичи

- Отправка уведомлений обо всех важных действиях вам в Telegram (комментарии,
  PR, и прочее), с текстом комментария, вложениями, и другим контекстом.
- Отправка ответов через Telegram.
- По желанию пользователя, опциональное отключение уведомлений ночью и в
  выходные / праздники вашей страны.

## Ограничения

- Установка замороченная, боту нужен доступ к базе и сразу несколько
  токенов/паролей — писалось давно, на момент написания API gitea не имел
  нужной функциональности, а переделывать хорошо работающий пять лет бот у меня
  нет желания.
- Поддерживается только Gitea/Forgejo поверх PostgreSQL.
- Бот отвечает на русском или английском, ориентируясь на язык профиля в
  Telegram. Для личных чатов он запоминает язык до перезапуска. Если язык
  неизвестен или не поддерживается, используется `BOT_LANGUAGE` (по умолчанию
  `ru`).

## Установка

Для аутентфикации пользователей в боте он должен получать входящие запросы по
адресу типа `https://dev.example.com/telegram-notifications/*`. В моём случае
Gitea стоит за Caddy, бот висит в соседнем контейнере, и конфиг Caddy содержит
следующее:

```
dev.example.com {
    reverse_proxy /telegram-notifications/* telegram:3000
    reverse_proxy gitea:3000
}
```

Идём к [`@BotFather`](https://t.me/BotFather), создаём бота с любым именем и
запоминаем токен.

Выполняем содержимое [`schema.sql`](schema.sql) на базе gitea. Создаём в базе
пользователя, имеющего права на чтение из таблиц gitea[^1], а также права на
запись в:

- `notification`
- `access_token`
- все таблицы схемы `telegram`

[^1]:
    проще выдать все — он в любом случае должен иметь доступ к самым
    «секретным»; если выдавать ко всем не устраивает, смотрите исходники.

Идём на страницу приложений в вашей копии gitea по адресу вида:

- https://dev.example.com/-/admin/applications

Создаём новый OAuth Application с любым именем и redirect URL следующего
формата:

- https://dev.example.com/telegram-notifications/login

Запоминаем выданный токен и ID.

Создаём пользователя, имеющего доступ ко всем необходимым репозториям.
Закодируйте его имя и пароль в `base64` и запишите результат:

```bash
printf '%s:%s' username password | base64
```

Зайдите в настройки этого пользователя на страницу формата:

- https://dev.example.com/user/settings/applications

Создайте токен с любым именем, имеющий права на чтение `issue` во всех
репозиториях. Запомните его.

Для учёта праздников создайте ключ Google Calendar API (`GOOGLE_API_KEY`).
По умолчанию используется календарь Казахстана (`HOLIDAY_COUNTRY=kz`) и
часовой пояс `HOLIDAY_TIMEZONE=Asia/Almaty`. Для другой страны укажите её код
в Google Calendar (например, `usa` для США) или полный идентификатор календаря
в `HOLIDAY_CALENDAR_ID`. Рабочие дни и часы задаются через
`WORK_DAYS=mon,tue,wed,thu,fri`, `WORK_START=08:00` и `WORK_END=19:00`.

Сгенерируйте любой случайный качественный пароль, необходимый для регистрации
пользователей (пользователи его не увидят и не будут использовать, он известен
только самому боту и нужен для защиты процесса аутентификации).

Всё, теперь поднимаем контейнер с ботом, подставляя свои параметры в переменные
окружения. Я использую следующий конфиг `docker-compose`:

```yml
telegram:
  image: ghcr.io/hg/gitea-telegram:master
  restart: unless-stopped
  environment:
    - GITEA_URL=https://dev.example.com/
    - DB_HOST=хост-базы-данных
    - DB_NAME=имя-базы-данных
    - DB_USER=пользователь-базы-для-бота
    - DB_PASS=пароль-пользователя-базы
    - TELEGRAM_TOKEN=токен-бота-выданный-bot-father
    - GITEA_TOKEN=токен-пользователя-в-gitea-для-отправки-вложений
    - OAUTH_CLIENT_ID=идентификатор-oauth-приложения-в-gitea
    - OAUTH_CLIENT_SECRET=секрет-этого-приложения
    - GITEA_AUTH_BASIC=закодированный-base64-логин:пароль-пользователя-telegram
    - OAUTH_STATE_SECRET=любой-случайный-качественный-пароль
    - GOOGLE_API_KEY=опциональный-ключ-google-api
```

Можно разместить ссылку на бота в заголовке вашей gitea, создав файл по пути:

```
GITEA_ROOT/gitea/templates/custom/extra_links.tmpl
```

со следующим содержимым:

```go
{{ if .IsSigned }}

<style>
  .x-custom-svg {
    margin-right: 8px;
  }
</style>

<a class="item" href="https://t.me/my_gitea_bot">

  <svg class="svg x-custom-svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240" width="16" height="16">
    <defs>
      <linearGradient id="a" x1=".667" x2=".417" y1=".167" y2=".75">
        <stop offset="0" stop-color="#37aee2"/>
        <stop offset="1" stop-color="#1e96c8"/>
      </linearGradient>
      <linearGradient id="b" x1=".66" x2=".851" y1=".437" y2=".802">
        <stop offset="0" stop-color="#eff7fc"/>
        <stop offset="1" stop-color="#fff"/>
      </linearGradient>
    </defs>
    <circle cx="120" cy="120" r="120" fill="url(#a)"/>
    <path fill="#c8daea" d="M98 175c-3.888 0-3.227-1.468-4.568-5.17L82 132.207 170 80"/>
    <path fill="#a9c9dd" d="M98 175c3 0 4.325-1.372 6-3l16-15.558-19.958-12.035"/>
    <path fill="url(#b)" d="M100.04 144.41l48.36 35.729c5.519 3.045 9.501 1.468 10.876-5.123l19.685-92.763c2.015-8.08-3.08-11.746-8.36-9.349l-115.59 44.571c-7.89 3.165-7.843 7.567-1.438 9.528l29.663 9.259 68.673-43.325c3.242-1.966 6.218-.91 3.776 1.258"/>
  </svg>

  Уведомления

</a>

{{ end }}
```

и перезапустив gitea.

Открываем беседу с ботом, он сообщит вам о дальнейших действиях. Каждый
пользователь регистрирует сам себя отдельно.

# English

# Gitea / Forgejo notifications in Telegram

Gitea/Forgejo can notify you in the web UI or by email. This bot forwards
those notifications to Telegram — and lets you act on them without opening
the browser.

## Running tests

Run `go test ./...` as a non-root user with `initdb` and `pg_ctl` on
`PATH` or discoverable through `pg_config --bindir`. The tests create a
temporary PostgreSQL cluster on a private Unix socket and use local HTTP
fakes for Gitea and Telegram. They do not need an existing database, a bot
token, or `.env.local`.
Run `go test -short ./...` to skip the PostgreSQL tests.

## Features

- Notifications for comments, reviews, and issue/PR events (opened, closed,
  reopened, merged, assignee changes, review requested or dismissed, code
  comments, …), with the author, repository, and issue/PR linked in the
  header.
- Comment text converted from Markdown to Telegram HTML (emphasis, code,
  tables, blockquotes, task lists, links, …). Overly long comments are
  truncated to a single message instead of failing outright.
- Attachments in comments are downloaded from Gitea and sent along as
  photos or files.
- Reply to a bot message in Telegram to post a comment on Gitea. Edit your
  Telegram message to edit that comment, or press the delete button under
  it.
- Buttons on notifications to start/stop the issue stopwatch, or to
  unsubscribe from the issue.
- Commands: `/subscribe` (OAuth sign-up), `/unsubscribe`, `/settings`
  (toggle notifications during off hours), and `/help`.

Outside working hours, subscriptions with off-hours notifications enabled
receive messages without sound. Turning off that setting in `/settings`
pauses delivery for that subscription during off hours. The default schedule
is Monday–Friday, 08:00–19:00 in Asia/Almaty, with Kazakh holidays when a
Google Calendar key is configured.

## Limitations

- Gitea/Forgejo on PostgreSQL only.
- The bot talks directly to the Gitea database: it reads notifications,
  comments, and issues, and writes its own `telegram` schema tables (plus
  notification status, token ownership, and issue watches). Setup
  therefore needs database permissions and several tokens/secrets — see
  Installation.
- The bot supports Russian and English and follows the sender's Telegram
  profile language. It remembers the latest language it saw in each private
  chat for notifications and sign-up until the bot restarts. Unknown and
  unsupported languages, and notifications sent to group chats, use
  `BOT_LANGUAGE` (`ru` by default; `en` is also supported).

## Installation

### 1. Route the auth endpoints to the bot

Users sign in via OAuth, so the bot must be reachable at
`https://your-gitea-instance/telegram-notifications/*`. In the author's
setup Gitea sits behind Caddy and the bot runs in a neighbouring container:

```
dev.example.com {
    reverse_proxy /telegram-notifications/* telegram:3000
    reverse_proxy gitea:3000
}
```

Replace `dev.example.com` with your instance's host.

### 2. Create the Telegram bot

Talk to [`@BotFather`](https://t.me/BotFather), create a bot under any
name, and save the token it gives you.

### 3. Prepare the database

Run [`schema.sql`](schema.sql) against the Gitea database; it creates the
`telegram` schema and tables. Then create a database user for the bot with
read access to the Gitea tables, and write access to:

- `notification`
- `access_token`
- `issue_watch`
- all tables in the `telegram` schema

Granting the bot user broader rights is simpler and, in practice, just as
easy to reason about — it needs access to the most sensitive tables
anyway. If you prefer least privilege, derive the exact list from the
queries in [`internal/store`](internal/store).

### 4. Create an OAuth application

In your Gitea instance go to the admin applications page, e.g.
`https://dev.example.com/-/admin/applications`, and create an OAuth
application with a redirect URL of:

```
https://dev.example.com/telegram-notifications/login
```

Save the client ID and client secret.

### 5. Create a service Gitea user

The bot needs a service account that can read attachments across the
repositories you care about:

1. Create the user and give it access to those repositories.
2. In its settings (`https://dev.example.com/user/settings/applications`),
   create an access token with read access to issues in all repositories.
   This becomes `GITEA_TOKEN`.
3. Encode its username and password to base64 — the bot uses HTTP Basic
   auth with these credentials to mint a per-user token for everyone who
   subscribes, so in the author's deployment this account is a site
   admin:

   ```bash
   printf '%s:%s' username password | base64
   ```

   The result becomes `GITEA_AUTH_BASIC`.

### 6. Optional: off-hours schedule and holidays

| Variable | Default | Meaning |
| --- | --- | --- |
| `HOLIDAY_TIMEZONE` | `Asia/Almaty` | IANA timezone for work hours, weekdays, and holiday dates. |
| `HOLIDAY_COUNTRY` | `kz` | Country code used by Google Calendar, e.g. `usa` for the United States or `uk` for the United Kingdom. |
| `HOLIDAY_CALENDAR_ID` | Derived from `HOLIDAY_COUNTRY` | Full Google Calendar ID for a custom calendar of all-day events. Overrides the country. |
| `WORK_DAYS` | `mon,tue,wed,thu,fri` | Comma-separated three-letter weekday names. |
| `WORK_START` | `08:00` | First working minute, local time (`HH:MM`). |
| `WORK_END` | `19:00` | First off-hours minute, later on the same day (`HH:MM`, or `24:00` for midnight). |
| `GOOGLE_API_KEY` | Unset | Google API key with Calendar API access. Without it, only the configured work schedule is checked. |

### 7. Pick the OAuth state secret

Generate any long, random, strong secret for `OAUTH_STATE_SECRET`. The
bot uses it to sign the OAuth state parameter during sign-up; users never
see or use it, and the bot refuses to start without it.

### 8. Run the container

Start the bot with your parameters in the environment. The author's
`docker-compose` service looks like this:

```yml
telegram:
  image: ghcr.io/hg/gitea-telegram:master
  restart: unless-stopped
  environment:
    - GITEA_URL=https://dev.example.com/
    - DB_HOST=database-host
    - DB_NAME=database-name
    - DB_USER=database-user-for-bot
    - DB_PASS=database-user-password
    - TELEGRAM_TOKEN=bot-token-provided-by-bot-father
    - GITEA_TOKEN=gitea-user-token-for-sending-attachments
    - OAUTH_CLIENT_ID=gitea-oauth-application-id
    - OAUTH_CLIENT_SECRET=this-application-secret
    - GITEA_AUTH_BASIC=base64-encoded-telegram-user-login:password
    - OAUTH_STATE_SECRET=any-random-strong-password
    - GOOGLE_API_KEY=optional-google-api-key
```

`GITEA_URL` is your Gitea instance's public base URL (with a trailing
slash). Everything except `GOOGLE_API_KEY` is required.

### 9. Subscribe your users

Open a chat with the bot and send `/subscribe`. It replies with a link to
your Gitea instance; follow it, approve access, and the bot creates a
per-user access token (`write:issue` scope — used to post, edit, and
delete comments and to toggle stopwatches on your behalf) and subscribes
your chat. Every user registers separately this way.

### Optional: link to the bot in the Gitea header

Create `GITEA_ROOT/gitea/templates/custom/extra_links.tmpl` with the
following content (replace `my_gitea_bot` with your bot's username), then
restart Gitea:

```go
{{ if .IsSigned }}

<style>
  .x-custom-svg {
    margin-right: 8px;
  }
</style>

<a class="item" href="https://t.me/my_gitea_bot">

  <svg class="svg x-custom-svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240" width="16" height="16">
    <defs>
      <linearGradient id="a" x1=".667" x2=".417" y1=".167" y2=".75">
        <stop offset="0" stop-color="#37aee2"/>
        <stop offset="1" stop-color="#1e96c8"/>
      </linearGradient>
      <linearGradient id="b" x1=".66" x2=".851" y1=".437" y2=".802">
        <stop offset="0" stop-color="#eff7fc"/>
        <stop offset="1" stop-color="#fff"/>
      </linearGradient>
    </defs>
    <circle cx="120" cy="120" r="120" fill="url(#a)"/>
    <path fill="#c8daea" d="M98 175c-3.888 0-3.227-1.468-4.568-5.17L82 132.207 170 80"/>
    <path fill="#a9c9dd" d="M98 175c3 0 4.325-1.372 6-3l16-15.558-19.958-12.035"/>
    <path fill="url(#b)" d="M100.04 144.41l48.36 35.729c5.519 3.045 9.501 1.468 10.876-5.123l19.685-92.763c2.015-8.08-3.08-11.746-8.36-9.349l-115.59 44.571c-7.89 3.165-7.843 7.567-1.438 9.528l29.663 9.259 68.673-43.325c3.242-1.966 6.218-.91 3.776 1.258"/>
  </svg>

  Notifications

</a>

{{ end }}
```

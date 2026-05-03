English version is [below](#English) (translated by Gemma4 — sorry about that).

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
- Бот не переведён на другие языки, и в коде ничего для этого нет. Локализация
  потребует вкручивания чего-то вроде `i18next`.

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

Если вы хотите иметь возможность автоматически отключать уведомления в выходные
дни, создайте в своей гугловской учётке токен с правами на чтение Calendar API.

Сгенерируйте любой случайный качественный пароль, необходимый для регистрации
пользователей (пользователи его не увидят и не будут использовать, он известен
только самому боту и нужен для защиты процесса аутентификации).

Всё, теперь поднимаем контейнер с ботом, подставляя свои параметры в переменные
окружения. Я использую следующий конфиг `docker-compose`:

```yml
telegram:
  image: ghcr.com/hg/gitea-telegram:master
  restart: unless-stopped
  environment:
    - DB_HOST=пользователь-базы-для-бота
    - DB_PASS=пароль-пользователя-базы
    - TELEGRAM_TOKEN=токен-бота-выданный-bot-father
    - GITEA_TOKEN=токен-пользователя-в-gitea-для-отправки-вложений
    - OAUTH_CLIENT_ID=идентификатор-oauth-приложения-в-gitea
    - OAUTH_CLIENT_SECRET=секрет-этого-приложения
    - GITEA_AUTH_BASIC=закодированный-base64-логин:пароль-пользователя-telegram
    - OAUTH_STATE_SECRET=любой-случайный-качественный-пароль
    - GOOGLE_API_KEY=опциональный-ключ-google-api
    - LANGUAGE=ru
  volumes:
    - /etc/localtime:/etc/localtime:ro
    - /etc/timezone:/etc/timezone:ro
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

# Gitea / Forgejo Notifications in Telegram

The built-in Gitea/Forgejo notification sender works either only on the website
itself or sends them via email.

This middleware allows you to forward notifications to your Telegram.

## Features

- Sending notifications about all important actions to your Telegram (comments,
  PRs, etc.), including comment text, attachments, and other context.
- Sending replies via Telegram.
- Optional disabling of notifications at night and on weekends/holidays in your
  country, as per user preference.

## Limitations

- The installation is complex; the bot needs database access and several
  tokens/passwords at once — it was written a long time ago, and at the time of
  writing, the Gitea API lacked the necessary functionality, and I have no
  desire to rewrite a bot that has been working well for five years.
- Only supports Gitea/Forgejo on top of PostgreSQL.
- The bot is not translated into other languages, and there is nothing in the
  code for this. Localization would require integrating something like
  `i18next`.

## Installation

To authenticate users in the bot, it must receive incoming requests at an
address like `https://dev.example.com/telegram-notifications/*`. In my case,
Gitea is behind Caddy, the bot runs in a neighboring container, and the Caddy
config contains the following:

```
dev.example.com {
    reverse_proxy /telegram-notifications/* telegram:3000
    reverse_proxy gitea:3000
}
```

Go to [`@BotFather`](https://t.me/BotFather), create a bot with any name, and
remember the token.

Execute the contents of [`schema.sql`](schema.sql) on the Gitea database.
Create a user in the database with read permissions for Gitea tables[^1], as
well as write permissions for:

- `notification`
- `access_token`
- all tables in the `telegram` schema

[^1]:
    it is easier to grant all permissions — it must have access to the most
    "secret" ones anyway; if granting all is not acceptable, see the source
    code.

Go to the applications page in your Gitea instance at an address like:

- https://dev.example.com/-/admin/applications

Create a new OAuth Application with any name and a redirect URL in the
following format:

- https://dev.example.com/telegram-notifications/login

Remember the issued token and ID.

Create a user who has access to all necessary repositories. Encode their
username and password in `base64` and save the result:

```bash
printf '%s:%s' username password | base64
```

Go to this user's settings at a page in this format:

- https://dev.example.com/user/settings/applications

Create a token with any name that has read permissions for `issue` in all
repositories. Remember it.

If you want the ability to automatically disable notifications on weekends,
create a token in your Google account with read permissions for the Calendar
API.

Generate any random strong password required for user registration (users will
not see or use it; it is known only to the bot itself and is needed to protect
the authentication process).

That's it, now start the bot container, plugging in your parameters into the
environment variables. I use the following `docker-compose` config:

```yml
telegram:
  image: ghcr.com/hg/gitea-telegram:master
  restart: unless-stopped
  environment:
    - DB_HOST=database-user-for-bot
    - DB_PASS=database-user-password
    - TELEGRAM_TOKEN=bot-token-provided-by-bot-father
    - GITEA_TOKEN=gitea-user-token-for-sending-attachments
    - OAUTH_CLIENT_ID=gitea-oauth-application-id
    - OAUTH_CLIENT_SECRET=this-application-secret
    - GITEA_AUTH_BASIC=base64-encoded-telegram-user-login:password
    - OAUTH_STATE_SECRET=any-random-strong-password
    - GOOGLE_API_KEY=optional-google-api-key
    - LANGUAGE=en
  volumes:
    - /etc/localtime:/etc/localtime:ro
    - /etc/timezone:/etc/timezone:ro
```

You can place a link to the bot in your Gitea header by creating a file at the
path:

```
GITEA_ROOT/gitea/templates/custom/extra_links.tmpl
```

with the following content:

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

and restarting Gitea.

Open a chat with the bot, and it will inform you of the next steps. Each user
must register themselves separately.

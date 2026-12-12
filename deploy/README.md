# Деплой на сервер `nous`

По правилам Nous: без Docker, свой пользователь, systemd, `/opt` + `/etc` + `/var/lib`, Caddy.

| Что | Где |
|---|---|
| бинарник | `/opt/vft-indexer/vft-indexer` (меняет `../deploy.sh`) |
| настройки | `/etc/vft-indexer/env` (образец — `env.example`) |
| база SQLite | `/var/lib/vft-indexer/vft-indexer.db` |
| юнит | `/etc/systemd/system/vft-indexer.service` (копия — `vft-indexer.service`) |
| API | `127.0.0.1:8090`, снаружи — `https://app.votefortruth.org/api/*` (Caddy срезает `/api`) |

## Первая установка (один раз)

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin vft-indexer
sudo install -d -o root -g root -m 755 /opt/vft-indexer /etc/vft-indexer
sudo install -d -o vft-indexer -g vft-indexer -m 750 /var/lib/vft-indexer
sudo install -m 644 env.example /etc/vft-indexer/env            # поправить при необходимости
sudo install -m 644 vft-indexer.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable vft-indexer
../deploy.sh                                                     # бинарник и запуск
```

## Алерты

Как у Эфира и Айды: бот `@VoteForTruthBot` пишет в закрытый служебный Telegram-канал.

- **Падение** — `notify-failure.sh` в `ExecStopPost` юнита: systemd перезапускает
  индексатор сам, а скрипт сообщает причину.
- **Зависание** — `watch.sh` по таймеру `vft-indexer-watch.timer` раз в 5 минут: если
  последний обработанный блок (`/health`) не двигается 10 минут или API не отвечает —
  один алерт, и ещё один, когда индексатор снова пошёл.
- **Новые вопросы** — `new-questions.py` по таймеру `vft-indexer-news.timer` раз в минуту:
  каждый новый вопрос (не аргумент) — в канал: текст, источник, автор, ссылка в Mini App и
  команда `hide`. Первый запуск только запоминает уже имеющиеся вопросы.

Скрипты ставит в `/opt/vft-indexer` `../deploy.sh`. Один раз на сервере:

```bash
sudo install -m 600 alert.env.example /etc/vft-indexer/alert.env   # вписать токен бота и chat_id канала
sudo install -m 644 vft-indexer.service vft-indexer-watch.service vft-indexer-watch.timer vft-indexer-news.service vft-indexer-news.timer /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now vft-indexer-watch.timer vft-indexer-news.timer
```

`chat_id` канала: бот — администратор канала, в канале опубликовать любое сообщение, затем
`curl -s "https://api.telegram.org/bot<токен>/getUpdates"` → `channel_post.chat.id`.
Проверить падение: `sudo kill -9 $(systemctl show -p MainPID --value vft-indexer)`.

## Модерация

```bash
sudo -u vft-indexer /opt/vft-indexer/vft-indexer -db /var/lib/vft-indexer/vft-indexer.db hide <statement> "<причина>"
sudo -u vft-indexer /opt/vft-indexer/vft-indexer -db /var/lib/vft-indexer/vft-indexer.db unhide <statement>
```

## Смена сети или мастера

Поправить `VFT_NETWORK` / `VFT_MASTER` в `/etc/vft-indexer/env`, удалить базу (данные
другого мастера не нужны, всё восстановится сканированием) и перезапустить:
`sudo systemctl stop vft-indexer && sudo rm -f /var/lib/vft-indexer/vft-indexer.db* && sudo systemctl start vft-indexer`.

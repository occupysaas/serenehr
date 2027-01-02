# Backups

A backup is one encrypted file with the whole database: people, pay, time off, photos, employee
files, accounts and the log. Because employee files are kept in the database, backups grow with the
files you keep. `backup.sh` and `restore.sh` come with each release, and are in `scripts/` here. Put
them beside `compose.yaml` and run them there. After downloading them: `chmod +x backup.sh restore.sh`.

## Once: make a key

```bash
docker compose run --rm backup backup-key
```

It is important to write `backup` first: what this service prints is in no log.

- Put the **private key** into a password manager, or print it. Don't keep it on this server.
  **Without it nobody can open a backup. We can't either.**
- Put the **public key** into `.env`:

  ```bash
  echo 'SERENEHR_BACKUP_KEY=age1...' >> .env
  ```

Two people can each have a key: write both public keys with a comma between them. Either private
key opens a backup.

## Each night

`./backup.sh /path/to/backups` writes a file such as `serenehr-2026-12-30T020000Z.backup`. If
something fails, it says so and leaves no file.

Let the computer run it, for example with `crontab -e`. This also deletes backups after 30 days,
but only when a new one was made. You get an email only if something is written, such as an error:

```cron
MAILTO=you@example.com
0 2 * * * cd /srv/serenehr && ./backup.sh /srv/backups >/dev/null && find /srv/backups -name 'serenehr-*.backup' -mtime +30 -delete
```

Then **copy the files to another computer or storage.** A backup beside the database burns with it.

Backups have people's data for as long as you keep them, also of those you deleted since. Say that to
whoever asks for deletion. From time to time, keep the list under **Records**, **Deletions** as a file in
another place: after restoring, it says what to [delete again](retention.md#backups).

## Restore

**On another computer,** use a new, empty folder with the `compose.yaml` and `restore.sh` of the version
that made the backup, or a later one. Put your settings into `.env`, also `SERENEHR_VERSION`, but don't
start SereneHR yet:

```bash
./restore.sh serenehr-2026-12-30T020000Z.backup   # asks for the private key
docker compose up -d --no-build
```

It checks the whole file first, and only restores into an empty database.

An old backup also brings back accounts, access and tokens that were removed since. Go through
them before you let people in. Then [delete again](retention.md#backups) what was deleted since.

### Try it now and then

A backup that was never restored is only a hope. Try it on another computer if you can. In a second
folder on the same computer, **first give the copy a name of its own.** Without it, both folders use the
same database, and the last command below would delete the real one:

```bash
echo COMPOSE_PROJECT_NAME=serenehr-try >> .env
echo SERENEHR_PORT=8081 >> .env
```

Leave the mail server settings (`SERENEHR_SMTP_*`) out of the copy's `.env`, so a restored copy doesn't send real reminder emails to people.

Then restore as above, and look around at <http://127.0.0.1:8081>. To delete the copy:

```bash
docker compose -p serenehr-try down --volumes
```

### Where there is a database already

To go back to an older day in the folder that you always use, keep today's database aside first:

```bash
docker compose stop serenehr
docker compose exec db psql -U serenehr -d postgres -c 'ALTER DATABASE serenehr RENAME TO before'
docker compose exec db psql -U serenehr -d postgres -c 'CREATE DATABASE serenehr'
```

Then run `restore.sh` and start SereneHR, as above. When all is well, `DROP DATABASE before` in the same way deletes it for good.

## What isn't in it

The settings in `.env`, such as the secret for single sign-on, and the private key. Keep both in a
password manager.

## Without Docker

```bash
set -o pipefail
export SERENEHR_BACKUP_KEY=age1...
pg_dump -Fc -h db.example.com -U serenehr serenehr | serenehr encrypt > new.backup || rm new.backup
```

Put the database's password into `~/.pgpass`: others on the computer can see what is in a command.

`serenehr decrypt` reads a line with the private key and then the backup, and writes a file for
`pg_restore`. Use what it writes only if it ends without an error. The files have the format of
[age](https://age-encryption.org), so its own program opens them too.

# Backups

A backup is one encrypted file with the whole database: people, pay, time off, photos, accounts and
the log. `backup.sh` and `restore.sh` come with each release, and are in `scripts/` here. Run them
in the folder with `compose.yaml`.

## Once: make a key

```bash
docker compose run --rm serenehr backup-key
```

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
but only when a new one was made:

```cron
MAILTO=you@example.com
0 2 * * * cd /srv/serenehr && ./backup.sh /srv/backups && find /srv/backups -name 'serenehr-*.backup' -mtime +30 -delete
```

Then **copy the files to another computer or storage.** A backup beside the database burns with it.

Backups have people's data for as long as you keep them, also of those you deleted since.

## Restore

Use a new, empty folder with the `compose.yaml` and `restore.sh` of the version that made the backup,
or a later one. Put the settings into `.env`, but don't start SereneHR yet:

```bash
./restore.sh serenehr-2026-12-30T020000Z.backup   # asks for the private key
docker compose up -d --no-build
```

It checks the whole file first, and only restores into an empty database. **Try this now and then
on another computer.** Delete that copy afterwards with `docker compose down --volumes`.

An old backup also brings back accounts, access and tokens that were removed since. Go through
them before you let people in.

**On a computer that has a database already,** keep the old one aside first:

```bash
docker compose stop serenehr
docker compose exec db psql -U serenehr -d postgres -c 'ALTER DATABASE serenehr RENAME TO before'
docker compose exec db psql -U serenehr -d postgres -c 'CREATE DATABASE serenehr'
```

When all is well, `DROP DATABASE before` in the same way deletes it for good.

## What isn't in it

The settings in `.env`, such as the secret for single sign-on, and the private key. Keep both in a
password manager.

## Without Docker

```bash
set -o pipefail
pg_dump -Fc "$SERENEHR_DATABASE_URL" | serenehr encrypt > new.backup || rm new.backup
```

`serenehr decrypt` reads a line with the private key and then the backup, and writes a file for
`pg_restore`. Use what it writes only if it ends without an error. The files have the format of
[age](https://age-encryption.org), so its own program opens them too.

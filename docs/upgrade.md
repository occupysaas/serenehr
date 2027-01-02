# Upgrade

You can go from any release to any later one. A preview such as `0.1.0-rc.1` can go to the previews
after it and to its release. Each is tried automatically with made-up data.

1. Read the [changelog](../CHANGELOG.md).
2. **Make a [backup](backup.md).** There is no other way back.
3. Keep a copy of `compose.yaml`, `backup.sh` and `restore.sh`, for the way back. Then get the new `compose.yaml`, `backup.sh` and `restore.sh` from the
   [release](https://github.com/occupysaas/serenehr/releases). If you changed `compose.yaml`, make the
   same changes again. `chmod +x backup.sh restore.sh` makes the scripts run.
4. Write the new version into `.env`, such as `SERENEHR_VERSION=0.1.0`.
5. Start it:

   ```bash
   docker compose pull serenehr db
   docker compose up -d --no-build
   ```

After the upgrade to the first version with [records](retention.md), an administrator confirms its rules before anything can be deleted
there. Until then everything is kept, and what the law may ask for about people who left can't be deleted.

SereneHR changes the database when it starts, all of it or nothing. People stay signed in.
`docker compose logs serenehr` says when it is ready, or what is wrong.

## Go back

An older version refuses a newer database, so this needs the backup from step 2. What people
entered since then is lost.

1. [Keep today's database aside](backup.md#where-there-is-a-database-already).
2. Put back the old `compose.yaml`, `backup.sh` and `restore.sh`, and the old version in `.env`.
3. `./restore.sh` with the backup, then `docker compose up -d --no-build`.

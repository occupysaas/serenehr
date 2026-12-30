# Upgrade

You can go from any release to any later one. A preview such as `0.1.0-rc.1` can go to the previews
after it and to its release. Each is tried automatically with made-up data.

1. Read the [changelog](../CHANGELOG.md).
2. **Make a [backup](backup.md).** There is no other way back.
3. Get the new `compose.yaml`, `backup.sh` and `restore.sh` from the
   [release](https://github.com/occupysaas/serenehr/releases). If you changed `compose.yaml`, make the
   same changes again.
4. Write the new version into `.env`, such as `SERENEHR_VERSION=0.1.0`.
5. Start it:

   ```bash
   docker compose pull serenehr db
   docker compose up -d --no-build
   ```

SereneHR changes the database when it starts, all of it or nothing. People stay signed in.
`docker compose logs serenehr` says when it is ready, or what is wrong.

## Go back

An older version refuses a newer database. Write the old version into `.env`, then
[restore the backup](backup.md#restore) from step 2. What people entered since is lost.

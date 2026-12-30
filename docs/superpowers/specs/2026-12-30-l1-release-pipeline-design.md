# L1: Releases, upgrade and backup

Status: waiting for the maintainer's approval.

## Goal

A company can install a released version, check that it is ours, move to the next one without losing
anything, and get everything back after a broken disk. Nobody who finds a backup can read it.

## What there is now

`compose.yaml` already names a released image, but none exists. Migrations run when the server
starts, only forward, and an older server refuses a newer database. Nothing makes backups.

## Approaches

**Releases**

- **Copy Gidora's workflow (chosen).** It has published releases, and waits for the maintainer
  before anything is public. Copied at commit `8df7ac78`, and named in NOTICE.
- **A release tool such as GoReleaser.** One more program to trust with the right to publish, for
  what a short script does.

**Encryption of backups**

- **[age](https://age-encryption.org), built into `serenehr` (chosen).** A public key on the server
  makes backups that only the private key opens, and that key is kept elsewhere. The format is
  open, so the separate `age` program opens a backup too. The library has the BSD-3-Clause license.
- **GnuPG.** Often installed, but easy to use wrongly, and not in our image.
- **A password.** It would have to be on the server, beside what it protects.

**Making the copy**

- **`pg_dump` from the database's own container (chosen).** It always fits the database's version.
- **A copy written by SereneHR itself.** Much code for what PostgreSQL does well.

## Releases

- The maintainer pushes a tag such as `v0.1.0-rc.1`. It must be on `main` and have a part in
  `CHANGELOG.md`.
- The workflow runs all of CI and the security checks, and builds the files. Then it waits for the
  maintainer's approval. Before that, nothing is public.
- Then it publishes the image `ghcr.io/occupysaas/serenehr:<version>` for amd64 and arm64, and a
  GitHub release with programs for Linux and macOS, each for both processors, `compose.yaml`,
  `backup.sh`, `restore.sh` and checksums. There is no `latest`.
- The image and every file get a signed proof that this workflow built them from this commit.
  `gh attestation verify` checks it. No signing key has to be kept.
- `RELEASING.md` has the steps, and what to do if something goes wrong.

**Version numbers.** Previews of 0.1.0 are `0.1.0-rc.1`, `0.1.0-rc.2` and so on, marked as
pre-releases. Later, `0.2.0` has new features and `0.1.1` only fixes.

## Backup

- `serenehr backup-key` makes a key pair. The private key goes to a password manager or on paper,
  and the public key into the settings as `SERENEHR_BACKUP_KEY`. Several public keys are possible.
- `backup.sh` copies the database, encrypts it on the way and writes one file with the day and time
  in its name. Nothing readable touches the disk. It writes under another name first, so that a copy
  that failed halfway never looks like a good one. Without a key it refuses.
- `restore.sh FILE` asks for the private key, checks the whole file before it changes anything, and
  restores into an empty database only. It never overwrites one.
- Underneath are `serenehr encrypt` and `serenehr decrypt`, for people with their own PostgreSQL.
- The guide `docs/backup.md` says how to run it each night, copy it to another computer, delete old
  ones, and try a restore now and then. It also says what isn't in a backup: the settings, and the
  private key. **Without the private key nobody can open a backup, and we can't help.** Restoring an
  old one also brings back accounts, access and tokens that were removed since.

## Upgrade

- `docs/upgrade.md`: read the changelog, make a backup, change the version, start. There is no way
  back except to restore the backup with the old version.
- Every release can go straight to every later one. A preview can go to the next previews and to its
  release.

## Checks in CI

- **Upgrade.** For each earlier release: start it with its own `compose.yaml`, fill it through the
  API, upgrade to the new code, and compare what an administrator, HR, a manager and an employee get
  for the same requests. Until there is a release, it starts from the commit where E7 merged.
- **Restore.** Make an encrypted backup of that company, restore it into a new installation, and
  compare the same answers. The log is still protected there.
- **Failures.** A wrong key, a changed byte, a file cut short, a database that isn't empty, and a
  `pg_dump` that stops halfway each give an error, and change nothing.
- `gate` needs these. They run only in GitHub Actions, one job for each earlier release.

## Out of scope

- Hosting, and sending backups to a storage service.
- Moving to a new major version of PostgreSQL. This becomes a known gap with a way around it.
- Programs for Windows: nothing tests them. Docker works there.
- Releasing 0.1.0 itself (L3).

## What it needs on GitHub

- An environment `production`, where only the maintainer approves, and only for tags that start
  with `v`. Gidora has the same.
- A rule that only the maintainer creates tags that start with `v`, and that nobody moves or deletes
  one.
- After the first release, the maintainer makes the image public once. GitHub offers that only on
  its website.

## Calls to check

1. Previews are called `0.1.0-rc.1`.
2. Backups are encrypted with age, a new library in the server.
3. `backup.sh` refuses to make an unencrypted copy.
4. A restore never overwrites a database.
5. Programs for Linux and macOS, not for Windows.
6. Every release upgrades to every later one, and CI tries each.
7. No built-in timetable for backups: the guide uses the computer's own.

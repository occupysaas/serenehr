# SereneHR

An open-source HR system for US companies with about 20 to 200 people: employee
records, time off and reviews. It is made to work with programs written for
BambooHR. It is an independent clean-room project, not affiliated with Bamboo HR
LLC: see [CLEAN_ROOM.md](CLEAN_ROOM.md).

**Status:** not released yet. Employee records, roles, time off and reports work. The
[roadmap](docs/paths/README.md) says what comes next, and you can
[vote for what comes after 0.1.0](https://github.com/occupysaas/serenehr/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

## Try it

With Docker or Podman and Compose:

```bash
docker compose up -d --build
docker compose run --rm serenehr add-user -email you@example.com -name "Your name" -admin
```

Then open <http://127.0.0.1:8080>. `docker compose run --rm serenehr help` lists the settings,
including single sign-on and email.

## Run it for real

- [Backups](docs/backup.md): encrypted, and how to restore one.
- [Upgrade](docs/upgrade.md) to another version.

## Take part

To help, read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem,
follow the [security policy](SECURITY.md).

## License

[Apache License 2.0](LICENSE).

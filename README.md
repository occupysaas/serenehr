# SereneHR

An open-source HR system for US companies with about 20 to 200 people: employee
records, time off and reviews. It is made to work with programs written for
BambooHR. It is an independent clean-room project, not affiliated with Bamboo HR
LLC: see [CLEAN_ROOM.md](CLEAN_ROOM.md).

**Status:** not released yet. Employee records, roles, time off, goals, reviews and reports work,
and people can be imported from a CSV file or a BambooHR account. The [roadmap](docs/paths/README.md) says what comes next, and you can
[vote for what comes after 0.1.0](https://github.com/occupysaas/serenehr/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/away-dark.png">
  <img src="docs/images/away-light.png" alt="Who is away in January 2027 at a bike shop: a calendar with a row for each person, bars for their time off, and stars for two holidays">
</picture>

An employee's job and pay over time, requests that wait for a manager, and the headcount by
department:

![A profile with the tab Job open: employment, the job history with two rows, and the pay history](docs/images/profile.png)
![Three requests for vacation, each with the days, the balance before and after, and buttons to approve or refuse](docs/images/approvals.png)
![The headcount of 11 people, split by department, and the 12 months before it](docs/images/reports.png)

It also works on phones, in dark colors, and in English, German, French, Portuguese and Hebrew:

![The directory in Hebrew, laid out from right to left, with names, jobs, email addresses and phone numbers](docs/images/directory-hebrew.png)

The people in these pictures are made up.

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
- [Keeping and deleting records](docs/retention.md): how long, and what to do when somebody asks.
- [Upgrade](docs/upgrade.md) to another version.

## Take part

To help, read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem,
follow the [security policy](SECURITY.md).

## License

[Apache License 2.0](LICENSE).

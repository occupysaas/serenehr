# Contributing to SereneHR

Thanks for your interest in SereneHR. This guide covers how to propose changes
and what every contribution must agree to.

## Before you start

1. **Read [CLEAN_ROOM.md](CLEAN_ROOM.md).** It says which sources you may use
   and who may observe BambooHR. Every contribution must follow it.
2. **Claim the work.** Pick a free item from the
   [roadmap](docs/paths/README.md#free-items) and comment `claiming` on its
   issue. Wait for the maintainer to add `claimed`. For a bug, comment on its
   issue.
3. **Agree on anything else first.** Open an issue before starting something
   substantial that isn't on the roadmap.

Report security problems in private, as [SECURITY.md](SECURITY.md) describes.

## Clean-room rules in short

[CLEAN_ROOM.md](CLEAN_ROOM.md) is the policy. These are the parts that are
easiest to get wrong:

- **Use only the permitted sources.** Ask the maintainer before using another.
- **Take the API description from BambooHR's MIT-licensed libraries,** record the
  commit and keep the notice. Its documentation site may be read, but nothing
  from it may be copied.
- **Don't read the code of Frappe HR or OrangeHRM.** They may be used as programs.
- **Don't test against BambooHR** unless the maintainer has authorized you.
  Only the maintainer's own account may be used.
- **Never inspect or copy** BambooHR's software, interface code, styles, icons,
  images, documentation or product text.
- **Never contribute confidential knowledge,** for example from an NDA or from
  employment at BambooHR.
- **Name the public source** of every API operation. When the sources leave a
  behavior open, choose one and record it in `docs/compat/decisions.md`.
- **Record the commit** when you take code from Gidora or another OccupySaaS
  project.
- **Give your agents the same rules.** You are responsible for what they read
  and write.

By opening a pull request, you confirm that your contribution was produced
under this policy.

## Rules

- **One roadmap item or one bug per pull request.** If an item seems to need
  more, raise it on its issue rather than widening it.
- **Tests are required.** New behavior comes with a test that fails without it.
  Anything with access checks is also tested with someone who isn't allowed.
- **The full test suite runs in GitHub Actions** once the first dozen or so items
  have merged. Until then, run it locally and say so in the pull request. Keep each test job under 15 minutes.
- **No required test measures time.** Performance tests are optional and
  started by hand.
- **One access rule.** Lists, search, reports, email and exports all ask
  `internal/access` what a person may see. Nothing decides it by itself.
- **Interface text is translatable,** and every page works with a keyboard.
- **Interface work follows the
  [UI/UX guidelines](docs/agents.md#uiux-guidelines).**
- **Never edit a migration that has merged.** A new one takes its number when
  its branch merges: the next one after the latest on `main`.
- **Dependencies** follow the licence rules in
  [CLEAN_ROOM.md](CLEAN_ROOM.md#dependencies).
- **No secrets or real data** in code, issues or logs. That includes a
  customer's exported employees. Write every issue as if it were public.

## Working on an item

1. Read its brief in [docs/paths](docs/paths/README.md).
2. **Spec:** settle the brief's open decisions in `docs/superpowers/specs/`, and
   get the maintainer's approval.
3. **Plan:** write the steps in `docs/superpowers/plans/`, and get the
   maintainer's approval before building.
4. **Build** on a branch in your fork, named after the brief, for example
   `e1-employees`.
5. **Open a pull request** against `main` that says `Closes #<issue>`. Say how
   the change follows [CLEAN_ROOM.md](CLEAN_ROOM.md), and name the public source
   of any compatible behavior.

The maintainer merges when CI is green. If you stop before then, comment
`released` on the issue and say where the work stands.

Most of SereneHR is built with AI coding agents.
[Working with agents](docs/agents.md) suggests who does what and has prompts for
building and reviewing. Whichever tools you use, the model that built a change
shouldn't be the one that reviews it.

## Changing the API contract

`api/openapi.json` is generated. Edit what it is made of, then run `npm ci && npm run generate`
in `api/`:

- `own.json` has our own operations, written by hand.
- `operations.json` lists the operations that we take from BambooHR's API, by the item that
  builds them. When you have built one, move it from `planned` to `built`.
- `bamboohr.json` is what `npm run extract` takes from BambooHR's MIT-licensed library. Run
  that first after adding an operation. Never edit the file.

`npm run dev:mock` in `web/` runs the interface against made-up answers to the whole
contract, also for operations that aren't built.

## Running the tests

Until CI runs by itself, `scripts/test-local.sh` runs what it would: Go and web checks and
BambooHR's own libraries side by side, then the browser tests. An operation that you add from
BambooHR's API also goes into both scripts in `compat/clients`. It needs Docker, Go, Node 22.12 or later and, once,
`npx playwright install chromium` in `web/`. `scripts/smoke-compose.sh` builds and tries the
image.

## Licence and sign-off

SereneHR is licensed under the
[Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0), and
contributions are accepted under the same terms.

Sign off every commit to certify the
[Developer Certificate of Origin 1.1](https://developercertificate.org/): that
you wrote the change, or otherwise have the right to submit it.

```bash
git commit -s -m "your message"
```

Use your real name and an email address you control. To sign off commits you've
already made, run `git rebase --signoff main`.

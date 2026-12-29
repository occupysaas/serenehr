# C1: Checks with BambooHR's own libraries

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

A program written with BambooHR's Python or PHP library works with SereneHR when only the address
and the key change.

## How the libraries are pointed at another server

- **A changed copy, or a changed method inside it.** Then it isn't their library any more.
- **A name such as `acme.bamboohr.com` that leads to us.** Needs a certificate for a name that isn't
  ours, and nobody could run their programs like that.
- **Their own setting (chosen).** `with_host(...)` in Python and `withHost(...)` in PHP. Both only
  speak HTTPS, so the test server has a certificate that the containers are told to trust.

## How it fits together

- `compat/clients/python` and `compat/clients/php` each have a script, the published library at a
  fixed version with checksums, and a Dockerfile. Nothing of the libraries is in the repository.
- `clients_test.go` starts the server with an empty database, makes a key and a time off policy, and
  runs both containers. It has the build tag `clients`, because it needs Docker or Podman.
- It notes which requests worked. **An operation of BambooHR's API that SereneHR has and a script
  didn't use fails the test.** So each new item adds its operations to both scripts.
- Run it with `scripts/test-local.sh clients`. CI has it as a job of its own.

## What it found

Fixed in SereneHR: decisions 35 and 36 in the [list](../../compat/decisions.md). Before this, a PHP
program couldn't read an employee or upload a photo.

These are faults in the libraries' own code. They would show with any server that answers as the
description says, though we only tried ours. The scripts go around them the way a program has to:

| Library | Fault | Instead |
|---|---|---|
| Python 2.0.0 | A photo is sent as JSON without the photo. | `_content_type="multipart/form-data"` |
| PHP 3.0.0 | Fails on the empty answer of a 204, and on pictures. | The `...Async` methods with `wait()`. They don't return the picture. |
| PHP 3.0.0 | Can't put its own objects or a `DateTime` in an address. | Arrays and text |

It can't tell what BambooHR's server does. The libraries take any column name in a table, so our
guesses for pay and employment status stay guesses.

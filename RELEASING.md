# Releasing SereneHR

Only the maintainer releases. A tag starts the `release` workflow, which tests
and builds everything and then **waits for the maintainer's approval**. Nothing
is public before that. After it, the image and the release are public at once.

## Steps

1. **Choose the version.** `0.2.0` for new features, `0.1.1` for fixes only,
   and `0.2.0-rc.1` to try things out. Give it a part in `CHANGELOG.md` through
   a pull request, headed `## 0.1.0`. That becomes the start of the release's
   text; `./scripts/release-text.sh 0.1.0 occupysaas/serenehr` shows all of it.
2. **Tag the merged commit** and push the tag:

   ```bash
   git switch main && git pull
   git tag -a v0.1.0 -m "SereneHR 0.1.0"
   git push origin v0.1.0
   ```

   The workflow runs all of CI and builds the archives. Then it stops at
   **approve**, and GitHub sends the maintainer a message.
3. **Check the archives** if you like. The run's page has them as the artifact
   `release`, for 7 days. `./serenehr version` prints the version.
4. **Approve.** On the run's page choose **Review deployments**, tick
   `production`, then **Approve and deploy**. The workflow pushes the image
   `ghcr.io/occupysaas/serenehr:0.1.0` and publishes the release. Choose
   **Reject** to stop, and nothing is published.
5. **Look at the release.** It has four archives, `compose.yaml`, `backup.sh`,
   `restore.sh` and `SHA256SUMS`, and a version with `-rc` is marked as a pre-release. This prints the version:

   ```bash
   docker run --rm ghcr.io/occupysaas/serenehr:0.1.0 version
   ```

## If something is wrong

- **The workflow failed by chance,** such as a lost connection: run the failed
  jobs again. If it says that a release exists already, look at that release
  first.
- **Before approving:** reject, fix the problem on `main`, and use the next
  number, such as `-rc.2`. Nobody can move or delete a version's tag, so that it
  always means the same code. A number that was left out harms nobody.
- **After approving:** never replace a version, because someone may have it
  already. Say what is wrong in its release text, and release a new version.

## After the very first release

GitHub makes a new image private. On the organisation's page choose **Packages**,
`serenehr`, **Package settings**, then **Change visibility** to public. Then try
the `docker run` line above on a computer that isn't signed in.

## Who can approve

The `production` environment, under **Settings > Environments**, names the
people who can approve, and allows only tags that start with `v`. Without its
**Required reviewers** the workflow wouldn't wait for anyone. Two rules under
**Settings > Rules** say that only administrators make version tags, and that
nobody changes them.

## Trying the build without a tag

This needs GNU tar, and changes nothing on GitHub:

```bash
./scripts/build-release.sh 0.1.0-test /tmp/serenehr-release
./scripts/smoke-compose.sh   # the image and compose.yaml, needs Docker
```

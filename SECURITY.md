# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub security advisories:
open the **Security** tab of this repository and choose **Report a vulnerability**.
Do not open a public issue for a vulnerability.

Include what you did, what happened, and the version (`deskpanel --version`).
Never include a real token from your config in a report.

## Supported versions

Only the latest release gets security fixes.

## Scope

In scope, for example: a status document or config that makes the program crash, hang, use unbounded
memory or write outside its state directory; a way around the allow list of the control API; a way to
make the panel show "healthy" from data that is stale, unreadable or invalid.

Out of scope: the machine the program runs on, and whoever can already write the status document or the
config file (they decide what the panel shows). See "Security notes" in the README.

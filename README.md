# trumfctl

A command line tool that reads your Trumf purchases and receipts, line by line, from KIWI, MENY, SPAR, Joker and the other NorgesGruppen stores.

The output is Markdown, so it reads well in a terminal and when an AI agent relays it into a chat. Every data command also prints JSON.

> trumfctl is unofficial and not affiliated with Trumf or NorgesGruppen. It reads the pages of trumf.no, which have no public API, so it can break when the site changes.

## Install

```bash
brew install langtind/tap/trumfctl
```

Or with Go:

```bash
go install github.com/langtind/trumfctl@latest
```

## Use

```bash
trumfctl login
trumfctl purchases
trumfctl purchases --year 2026 --month 11
trumfctl receipt <purchase-id>
trumfctl export --year 2026 > trumf-2026.json
```

`trumfctl login` opens trumf.no in a browser with [playwright-cli](https://github.com/microsoft/playwright-cli). Log in there with your phone number, password and SMS code, and press Enter in the terminal. trumfctl keeps the login cookie of trumf.no and checks it with Trumf. The password and the code never pass through it.

The login is the one of the trumf.no web site, not of the Trumf app, so the app stays logged in. It lasts a year, and every use moves that a year ahead. `trumfctl status` says how long it lasts.

An agent that drives the browser itself saves the state and pipes it in:

```bash
playwright-cli open https://www.trumf.no/trumf-profil --headed   # the user logs in here
playwright-cli state-save state.json
trumfctl login --state-stdin < state.json && rm state.json
```

trumf.no shows the purchases of the last twelve months, so an export of an older year comes out empty or partial.

## Good to know

- **One login per profile.** `--profile <name>`, or `TRUMFCTL_PROFILE`, keeps a second login apart, such as another person's account.
- **Move a login, never copy it.** The login cookie holds Trumf's refresh token, which trumf.no renews. Two copies that renew on their own can end each other. Use `trumfctl login move`, below.
- **Nothing is stored or sent elsewhere.** The tool talks only to `www.trumf.no`. The login stays in the system keyring or the encrypted file.

## On a server or in Docker

A Linux server or a container has no system keyring, so tell trumfctl to keep the login in an encrypted file instead:

```bash
export CTLKIT_KEYSTORE_DIR=/data/keystore                # the login goes in /data/keystore/trumfctl/
export CTLKIT_KEYSTORE_KEY="$(openssl rand -base64 32)"  # make it once, and keep it with the machine's other secrets
```

A server has no browser to log in with, so log in on your Mac and move the login. It goes through the pipe only, and is removed from the Mac once it is sent:

```bash
ssh <host> docker exec <container> trumfctl status       # check first: not logged in there yet
trumfctl login move | ssh <host> docker exec -i <container> trumfctl login receive
```

`login move` refuses to write to a terminal, and `login receive` to read from one. A login that is in the container already is kept unless you pass `login receive --replace`. A cron job that runs any command now and then keeps the login alive.

## For agents

```bash
trumfctl install-skill   # copies the skill to ~/.claude/skills
trumfctl schema          # every command, flag and error kind as JSON
```

Add `--json` to a data command for one JSON document on stdout, and `--fields id,store` to keep only some fields. A failed command exits with a code that says why: 2 wrong call, 3 not found, 4 not logged in, 7 service unavailable. With `--json` the error is a JSON document too.

## Develop

```bash
go build -o trumfctl .
make check
```

## License

MIT

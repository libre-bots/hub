# Libre Bots hub

The hub is a gRPC service that owns the Postgres database for a family of Discord bots. Bots do not talk to the
database; they call the hub with a per-bot token. It keeps which bot is in which guild, each guild's language,
pending deletion requests and statistics, the starboard bot's configuration (settings, emojis, display tiers) and
entries (which messages are on a board, their counts and posts), and runs the privacy operations, in one place. The
hub deletes what it stores for a guild 30 days after the bot left it, and writes daily figures.

## Run it

```sh
docker compose up
```

Postgres runs inside the compose project. The hub listens on `localhost:50051` (gRPC, plaintext, reflection on).
The compose file registers one bot, `example`, whose token is `dev-token`. The compose file is for development: its
token is public, it uses plaintext and it leaves reflection on. When you work on the code, use
`docker compose up --build`.

## Configuration

| Variable | Default | Rule |
|---|---|---|
| `DATABASE_URL` | none | Postgres connection string. Set this or `DATABASE_URL_FILE`, not both. |
| `DATABASE_URL_FILE` | none | Path to a file holding the connection string. |
| `HUB_LISTEN_ADDR` | `:50051` | Address to listen on. |
| `HUB_BOT_TOKENS` | empty | Comma-separated `name=sha256` entries. Names match `^[a-z][a-z0-9_]{1,31}$` and are not `all`; hashes are 64 lower-case hex characters; names and hashes must be unique. |
| `HUB_REFLECTION` | `false` | `true` or `false`. Turns gRPC reflection on. |
| `HUB_TLS_CERT_FILE` | none | Certificate file. Requires `HUB_TLS_KEY_FILE`. |
| `HUB_TLS_KEY_FILE` | none | Private key file. Requires `HUB_TLS_CERT_FILE`. |

Callers other than the Python client can send the metadata `libre-shards` to label the hub's log records with the
shards of their process: the ids in ascending order, joined by `,`, then `/` and the shard count, for example `0,1/4`.
The hub ignores a value that does not match `^[0-9]{1,5}(,[0-9]{1,5})*/[0-9]{1,5}$` or is longer than 512 characters;
the value never affects authentication or what a call does.

The binary has four subcommands: `serve` (the default), `token`, `health` and `version`.

## Bot tokens

```sh
docker run --rm ghcr.io/libre-bots/hub token
```

prints a new token and its SHA-256 hash. Put the hash into `HUB_BOT_TOKENS` as `name=hash`. Give the token to the
bot; it sends the token with every call. The hub only stores the hash.

## How the code works

**Protobuf and gRPC.** A `.proto` file declares services, which are groups of calls, and messages, which say what a
call takes and returns. `make generate` turns them into Go code for the hub and Python code for the bots. gRPC carries
a call over the network: a bot calls a method on a generated client, and the hub runs the Go method of the same name.

**Generated code.** Never edit `gen/`, `clients/python/src/librebots/*/v1/` or `internal/store/sqlc/` by hand. Change
the `.proto` file or the SQL query and run `make generate`.

**The path of one call.** Take `GuildJoined`, which a bot makes when it joins a guild:

```
proto/librebots/hub/v1/guilds.proto        declares GuildJoined in GuildService
bot calls GuildJoined on its client
  -> internal/server/auth.go               checks the token and finds the bot
  -> internal/server/recovery.go           turns a panic into an error for the bot
  -> internal/server/logging.go            logs the call if it failed
  -> internal/hub/guilds/guild_joined.go   the code of the call
  -> internal/store/sqlc                   runs the query from internal/store/queries/guilds.sql
  -> the answer goes back to the bot
```

`logging.go` logs only calls that failed with an internal or unknown error, or ran out of time. Successful calls and
other errors log nothing. The hub finds the Go method by its name: a method with a misspelled name still compiles, and
the call then answers "unimplemented"; a method with the right name but other parameters or results does not compile.

**The folders.**

- `cmd/hub`: the binary, with its subcommands and the configuration; it also schedules the hourly jobs
- `internal/server`: the gRPC server and what surrounds every call: authentication, logging, errors. It also holds the
  checks of Discord ids, shards and locales, the change events for the watch streams and the bots' data owners
- `internal/hub`: one folder per service, each with `service.go` and one file per call: `guilds`, `privacy` (with the
  30-day clean-up), `stats` (with the daily figures) and `info`
- `internal/starboard`: the starboard bot's services, one folder per service (`config`, `entries`), and its data owner
- `internal/store`: the database access, its queries and the generated code for them
- `internal/testkit`: helpers for the tests
- `migrations`: the database schema
- `proto`: the `.proto` files

**Adding a call.**

1. Declare the call inside an existing service in its `.proto` file.
2. If it needs a new query, add it to `internal/store/queries/<table>.sql`.
3. Run `make generate`.
4. Add `internal/hub/<service>/<call>.go`, named after the call in snake case, in the folder of its service, and
   `<call>_test.go` next to it. Starboard calls live in `internal/starboard/<service>/<call>.go` instead, and their
   queries in `internal/store/queries/starboard_<service>.sql`.

A call in an existing service needs no registration. A new service needs a new folder with `service.go` (the struct and
`Register`) and one line in `hub.Register` in `internal/hub/hub.go`. A new starboard service gets one line in
`starboard.Register` in `internal/starboard/starboard.go`, which registers it through `RegisterBot` so that only the
starboard bot can call it; in `hub.Register` it would be open to every bot. `cmd/hub/serve.go` calls `hub.Register` and
`starboard.Register`, so it is the one place where every service is registered.

## Starboard

The starboard services `librebots.starboard.v1.ConfigService` and `librebots.starboard.v1.EntryService`
answer only the bot named `starboard` in `HUB_BOT_TOKENS`. Other bots get `PERMISSION_DENIED`.

`ConfigService`:

- `GetConfig`: returns the config of one guild, created with the defaults when it has none.
- `WatchConfig`: streams each guild with a config on the bot's shards, then the changes; a marker ends the snapshot.
- `UpdateSettings`: changes the settings named in a mask, after checking the limits.
- `SetEmojis`: replaces the board emojis of a guild.
- `SetTiers`: replaces the display tiers of a guild.
- `ResetSettings`: puts the named settings of a guild back to the defaults; with none named, deletes its whole config.

`EntryService`:

- `GetEntry`: returns the entry of a message, found by the original, its post or the post's count message.
- `ReportStars`: takes the bot's evaluation of a message and tells it what to do with the post.
- `ConfirmPost`: confirms that the bot sent the post it was told to create, and returns the latest counts.
- `RemoveEntry`: handles a message whose original was deleted, and returns the post to delete, if any.
- `MarkPostRemoved`: records that someone deleted a post or its count message by hand, and applies `on_post_deleted`.
- `TakePostsToDelete`: hands the bot the messages of posts it still has to delete, each at most once an hour.
- `ConfirmPostDeleted`: tells the hub that such a message is gone, deleted by the bot or unknown to Discord.
- `GetFigures`: counts the bot's posts, their upvotes and its enabled boards across all guilds it is in, for its status.

`GetConfig`, `UpdateSettings`, `SetEmojis` and `SetTiers` need a guild the bot has reported as joined and has not left,
and so does `ReportStars` when a message gets its entry. For any other guild they answer `NOT_FOUND`, so configs and
entries only exist for guilds the 30-day clean-up knows.

A person's data is `starboard-entries`: the entries of messages they wrote. Deleting a person's data deletes those
entries and lists their posts for the bot to delete. Moderator decisions on a message belong to the server and stay. A
guild's data is `starboard-settings`, `starboard-emojis`, `starboard-tiers`, `starboard-entries`,
`starboard-message-flags` and `starboard-post-deletions`, the posts the bot still has to delete there. The hub removes
all of it with the guild's data and in the 30-day clean-up, except that `starboard-post-deletions` stays while the bot
is in the guild, so that it can finish deleting those posts. The hub clears a claim, its go-ahead to send a post, that
no post confirmed within a day.

## Development

You need [mise](https://mise.jdx.dev) and Docker.

```sh
mise install
```

- `make generate`: regenerate the Go, SQL and Python code from `proto/` and the queries
- `make lint`: `gofmt` (fails on unformatted Go files), `go vet`, `buf lint`, `sqlc diff` and `actionlint`
- `make test`: run the Go tests (they start Postgres with Docker)
- `make test-race`: the same with the race detector
- `make build`: build `bin/hub`
- `make python-lint`: ruff and pyright for the Python client
- `make python-test`: the Python client tests
- `make e2e`: end-to-end tests against a hub started with `docker compose up --build --wait`

## Python client

```sh
pip install librebots-hub
```

```python
import asyncio

from librebots.hub import connect
from librebots.hub.v1 import stats_pb2, stats_pb2_grpc


async def main() -> None:
    async with connect("localhost:50051", "dev-token", tls=False) as channel:
        stats = await stats_pb2_grpc.StatsServiceStub(channel).GetStats(stats_pb2.GetStatsRequest())
        print(stats.total.guild_count)


asyncio.run(main())
```

`tls` has to be given. With `tls=True`, `root_certificates` takes the CA certificate when the hub uses one of its own.

`shards` takes a function that returns the shard ids and the shard count of the process, for example
`lambda: ([0, 1], 4)`, or `None` while the shards are not known yet. The hub adds them to its log records, nothing else.

## Releases

A maintainer runs `release` in the Actions tab on `main` and chooses `patch`, `minor` or `major`, optionally as a
release candidate. The run publishes the image and the Python package.

## Hosting it yourself

- Keep the Postgres volume on encrypted storage. The database holds guild ids, their settings, the user ids of
  pending deletion requests and, for the starboard bot, the message, channel and author ids of starred messages.
- Never use `dev-token` outside development. Create tokens with `hub token`.
- Every call carries the bot's token. If hub and bots run on the same machine, the private container network is
  enough. If they run on different machines, either set `HUB_TLS_CERT_FILE` and `HUB_TLS_KEY_FILE` and connect with
  `tls=True`, or put them on an encrypted overlay network. Both machines must belong to the same swarm, and
  containers started with Docker Compose can only join the network if it is attachable:
  `docker network create --driver overlay --opt encrypted --attachable <name>`.
- Leave `HUB_REFLECTION` off.
- Run one hub process per database. Bots learn of changed settings from the process they are connected to, and a
  second process would not pass them on.
- A hub does not start against a database with a migration it does not know: a newer hub has changed the schema. To
  go back to that older version, restore the database as it was before the update.

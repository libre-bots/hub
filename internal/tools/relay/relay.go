// Package relay holds what the tools bot's gRPC service and the GitHub relay in internal/inbound share.
package relay

import "time"

// Bot is the name of the tools bot in HUB_BOT_TOKENS.
const Bot = "tools"

// MaxAge is how long a GitHub delivery is remembered and a message waits for Discord before it is dropped. With the
// sweep every SweepEvery, no message stays longer than a day.
const MaxAge = 23 * time.Hour

// SweepEvery is how often the hub deletes what is older than MaxAge.
const SweepEvery = 10 * time.Minute

// Package relay holds what the hub and the inbound program share about the GitHub relay of the tools bot.
package relay

import "time"

// Bot is the name of the tools bot in HUB_BOT_TOKENS.
const Bot = "tools"

// MaxAge is how long a GitHub delivery is remembered and a message waits for Discord before it is dropped.
const MaxAge = 24 * time.Hour

package server

import (
	"math"
	"regexp"

	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
)

const DefaultLocale = "en-US"

var localePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2}|-[0-9]{3})?$`)

// ShardOf returns the shard of the guild; shardCount must be at least 1.
func ShardOf(guildID uint64, shardCount uint32) uint32 {
	return uint32((guildID >> 22) % uint64(shardCount))
}

func ValidateShards(s *hubv1.ShardSet) error {
	if s.GetShardCount() < 1 || len(s.GetShardIds()) == 0 {
		return Error(codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS, "invalid shards")
	}
	seen := make(map[uint32]struct{}, len(s.ShardIds))
	for _, id := range s.ShardIds {
		if _, dup := seen[id]; dup || id >= s.ShardCount {
			return Error(codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS, "invalid shards")
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ValidateID accepts ids that fit a BIGINT and are not 0.
func ValidateID(id uint64) error {
	if id == 0 || id > math.MaxInt64 {
		return Error(codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID, "invalid id")
	}
	return nil
}

func ValidateLocale(locale string) error {
	if !localePattern.MatchString(locale) {
		return Error(codes.InvalidArgument, hubv1.Reason_REASON_INVALID_LOCALE, "invalid locale")
	}
	return nil
}

// OnShards reports whether the guild belongs to one of the shards in set.
func OnShards(guildID uint64, set *hubv1.ShardSet) bool {
	shard := ShardOf(guildID, set.ShardCount)
	for _, id := range set.ShardIds {
		if id == shard {
			return true
		}
	}
	return false
}

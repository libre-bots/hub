package entries_test

import (
	"context"
	"testing"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestMarkPostRemovedValidatesItsInput(t *testing.T) {
	c, _ := setup(t)
	for _, req := range []*starboardv1.MarkPostRemovedRequest{
		{MessageId: 1, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING},
		{GuildId: testGuild, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING},
	} {
		_, err := c.MarkPostRemoved(context.Background(), req)
		requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	}
	_, err := c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{MessageId: 1})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	_, err = c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{GuildId: testGuild})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	_, err = c.ListEntriesByAuthor(context.Background(), &starboardv1.ListEntriesByAuthorRequest{})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
}

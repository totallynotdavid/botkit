package community_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
)

func (r *room) expectReply(t *testing.T, from messaging.Address, text, want string) {
	t.Helper()

	got := r.says(t, from, text)
	if len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, want) {
		t.Errorf("%s got %+v, want %q", text, got, want)
	}
}

func TestACommunityKeepsAStickerAndSendsItLater(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	png := buildMediaFixture(t, "-f", "lavfi", "-i", "color=c=green:s=64x64:d=0.1", "-frames:v", "1", "sample.png")
	photo := &messaging.Media{Kind: messaging.MediaImage, MIME: pngMIME, Raw: png}

	chat.expectReply(t, fake.Ana, "!stickers", "No sticker is kept here yet.")
	chat.expectReply(t, fake.Ana, "!stickers keep cat", "Attach or reply to the sticker")

	if got := chat.replies(t, "!stickers keep Happy  Cat", photo); got.reaction != done {
		t.Fatalf("got %+v, want it kept", got)
	}

	assertStickerReply(t, chat.says(t, fake.Luis, "!sticker happy cat"), false, media.MaxStaticBytes)
	chat.expectReply(t, fake.Luis, "!sticker dog", `There is no sticker "dog". There are: happy cat.`)

	if got := chat.replies(t, "!stickers keep happy cat", photo); got.reaction != failed {
		t.Errorf("got %+v, want the taken name refused", got)
	}

	chat.expectReply(t, fake.Luis, "!stickers remove happy cat", noPermission)
	chat.expectReply(t, fake.Luis, "!stickers", "happy cat")

	if got := chat.says(t, fake.Ana, "!stickers remove happy cat"); got.reaction != done {
		t.Errorf("got %+v, want her own sticker removed", got)
	}

	chat.expectReply(t, fake.Ana, "!sticker happy cat", "No sticker is kept here yet.")
}

func TestAnAnimatedStickerIsKeptAsItIs(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	webp := buildMediaFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=1:size=512x512:rate=5", "-c:v", "libwebp_anim", "-loop", "0", "sample.webp")

	chat.replies(t, "!stickers keep test", &messaging.Media{Kind: messaging.MediaSticker, MIME: "image/webp", Raw: webp})

	got := chat.says(t, fake.Ana, "!sticker test")
	assertStickerReply(t, got, true, media.MaxAnimatedBytes)

	if !bytes.Equal(got.replies[0].Sticker.Data, webp) {
		t.Error("the sticker changed")
	}
}

func TestAnAIKeepsAndSendsAStickerByName(t *testing.T) {
	t.Parallel()

	chat := open(t)
	png := buildMediaFixture(t, "-f", "lavfi", "-i", "color=c=red:s=64x64:d=0.1", "-frames:v", "1", "sample.png")

	expectLast(t, chat.replies(t, `use keep_sticker {"name": "red"}`,
		&messaging.Media{Kind: messaging.MediaImage, MIME: pngMIME, Raw: png}), "Kept.")

	got := chat.says(t, fake.Luis, `use send_sticker {"name": "Red"}`)
	expectLast(t, got, "Sent.")

	if len(got.replies) != 2 || got.replies[0].Sticker == nil {
		t.Errorf("got %+v, want the sticker first", got)
	}

	expectLast(t, chat.says(t, fake.Luis, `use remove_sticker {"name": "red"}`), noPermission)
	expectLast(t, chat.says(t, fake.Ana, `use remove_sticker {"name": "red"}`), "Removed.")
}

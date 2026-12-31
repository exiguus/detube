package sitegen_test

import (
	"bytes"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

func TestLandingMixesChannels(t *testing.T) {
	t.Parallel()
	root := generateMixFixture(t)
	page := readGeneratedPage(t, root, "index.html")
	newest := pageSection(t, page, "<h2>Newest videos</h2>", "<h2>Channels</h2>")
	if got := bytes.Count(newest, []byte(`class="card"`)); got != 6 {
		t.Errorf("landing cards = %d, want 6", got)
	}
	requirePageOrder(t, newest,
		`href="/videos/a1.html"`,
		`href="/videos/b1.html"`,
		`href="/videos/a2.html"`,
		`href="/videos/b2.html"`,
		`href="/videos/a3.html"`,
		`href="/videos/b3.html"`,
	)
	for _, excluded := range []string{"a4", "b4", "other1"} {
		if bytes.Contains(newest, []byte(excluded)) {
			t.Errorf("channel-mixed newest list unexpectedly contains %s", excluded)
		}
	}
	requirePageOrder(t, page, "<h2>Channels</h2>", "<h2>Other videos (1)</h2>", "Video other1")
}

func generateMixFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := storage.New(root)
	channels := []*model.Channel{
		mixedFixtureChannel("UCa", "Alpha"),
		mixedFixtureChannel("UCb", "Beta"),
	}
	for _, channel := range channels {
		if err := store.SaveChannel(channel, "# Channel\n"); err != nil {
			t.Fatalf("save channel %s: %v", channel.ID, err)
		}
	}
	videos := []*model.Video{
		mixedFixtureVideo("UCa", "a1", "2026-12-20"),
		mixedFixtureVideo("UCa", "a2", "2026-12-19"),
		mixedFixtureVideo("UCa", "a3", "2026-12-18"),
		mixedFixtureVideo("UCa", "a4", "2026-12-17"),
		mixedFixtureVideo("UCb", "b1", "2026-12-16"),
		mixedFixtureVideo("UCb", "b2", "2026-12-15"),
		mixedFixtureVideo("UCb", "b3", "2026-12-14"),
		mixedFixtureVideo("UCb", "b4", "2026-12-13"),
	}
	for _, video := range videos {
		saveFixtureVideo(t, store, video)
	}
	other := statsFixtureVideo("other1", model.SectionOther, "2026-12-30", "2026-12-31T11:00:00Z")
	saveFixtureVideo(t, store, other)
	generator := sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 25,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	return root
}

func mixedFixtureChannel(channelID, name string) *model.Channel {
	channel := statsFixtureChannel()
	channel.ID = channelID
	channel.Name = name
	return channel
}

func mixedFixtureVideo(channelID, videoID, uploadDate string) *model.Video {
	video := statsFixtureVideo(videoID, model.SectionChannel, uploadDate, uploadDate+"T10:00:00Z")
	video.ChannelID = channelID
	video.Channel = channelID
	video.MediaFile = "media/channels/" + channelID + "/" + videoID + ".mp4"
	return video
}

func pageSection(t *testing.T, page []byte, start, end string) []byte {
	t.Helper()
	startIndex := bytes.Index(page, []byte(start))
	endIndex := bytes.Index(page, []byte(end))
	if startIndex < 0 || endIndex < 0 || endIndex <= startIndex {
		t.Fatalf("page section %q to %q not found", start, end)
	}
	return page[startIndex:endIndex]
}

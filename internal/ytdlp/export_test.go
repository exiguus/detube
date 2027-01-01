package ytdlp

func NewLimitBuffer(limit int) *limitBuffer {
	return newLimitBuffer(limit)
}

func NewTailBuffer(limit int) *tailBuffer {
	return newTailBuffer(limit)
}

const MaxStdoutBytes = maxStdoutBytes

const MaxStderrTail = maxStderrTail

const MaxPlaylistOwnerEntries = maxPlaylistOwnerEntries

func SinglePlaylistChannel(listing *PlaylistJSON) (string, bool) {
	return singlePlaylistChannel(listing)
}

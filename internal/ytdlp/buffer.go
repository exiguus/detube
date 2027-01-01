package ytdlp

// limitBuffer keeps at most limit bytes and records whether input was lost.
// Write always reports the full input length so the producing process is not
// terminated merely because the diagnostic buffer reached its bound.
type limitBuffer struct {
	data     []byte
	limit    int
	overflow bool
}

func newLimitBuffer(limit int) *limitBuffer {
	return &limitBuffer{data: nil, limit: limit, overflow: false}
}

func (b *limitBuffer) Write(input []byte) (int, error) {
	originalLen := len(input)
	remaining := b.limit - len(b.data)
	if remaining <= 0 {
		b.overflow = b.overflow || originalLen > 0
		return originalLen, nil
	}
	if len(input) > remaining {
		b.data = append(b.data, input[:remaining]...)
		b.overflow = true
		return originalLen, nil
	}
	b.data = append(b.data, input...)
	return originalLen, nil
}

func (b *limitBuffer) Bytes() []byte {
	return b.data
}

func (b *limitBuffer) Overflow() bool {
	return b.overflow
}

// tailBuffer retains only the newest limit bytes, which keeps the most
// useful final diagnostics while bounding memory use.
type tailBuffer struct {
	data  []byte
	limit int
}

func newTailBuffer(limit int) *tailBuffer {
	return &tailBuffer{data: nil, limit: limit}
}

func (b *tailBuffer) Write(input []byte) (int, error) {
	originalLen := len(input)
	if b.limit <= 0 {
		b.data = nil
		return originalLen, nil
	}
	if len(input) >= b.limit {
		b.data = append(b.data[:0], input[len(input)-b.limit:]...)
		return originalLen, nil
	}
	drop := len(b.data) + len(input) - b.limit
	if drop > 0 {
		copy(b.data, b.data[drop:])
		b.data = b.data[:len(b.data)-drop]
	}
	b.data = append(b.data, input...)
	return originalLen, nil
}

func (b *tailBuffer) String() string {
	return string(b.data)
}

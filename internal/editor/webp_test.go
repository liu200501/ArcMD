package editor

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
	"time"
)

func TestWebPFinitePlaybackAndThumbnail(t *testing.T) {
	data, err := os.ReadFile("../imagecodec/testdata/mixed-animation.webp")
	if err != nil {
		t.Fatal(err)
	}
	// Set the fixture's ANIM loop count to two complete plays.
	i := bytes.Index(data, []byte("ANIM"))
	if i < 0 || i+14 > len(data) {
		t.Fatal("missing animation header")
	}
	binary.LittleEndian.PutUint16(data[i+12:], 2)
	res, ok := DecodeAnimation(data)
	if !ok || len(res.Frames) != 3 || res.LoopCount != 2 {
		t.Fatal("missing frames or finite loop count")
	}
	for _, tc := range []struct {
		elapsed, next time.Duration
		index         int
	}{
		{0, 120, 0}, {440, 120, 0}, {600, 200, 1}, {879, 1, 2}, {880, 0, 2}, {2000, 0, 2},
	} {
		frame, next := res.frameAt(res.LoadedAt.Add(tc.elapsed * time.Millisecond))
		if frame != res.Frames[tc.index] || next != tc.next*time.Millisecond {
			t.Errorf("at %d ms: want frame %d and %d ms until repaint, got delay %v", tc.elapsed, tc.index, tc.next, next)
		}
	}
	thumb, err := DecodeThumbnail(data, 86)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := thumb.Size(); w != 86 || h != 48 {
		t.Fatalf("thumbnail = %dx%d", w, h)
	}
}

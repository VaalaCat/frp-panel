package ws

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestTLVMultiPacketRoundTrip(t *testing.T) {
	packets := [][]byte{[]byte("one"), {}, []byte("three")}
	var wire bytes.Buffer
	written, err := writeTLVBatch(&wire, packets)
	if err != nil {
		t.Fatal(err)
	}
	if written != int64(wire.Len()) {
		t.Fatalf("written=%d len=%d", written, wire.Len())
	}
	var got [][]byte
	err = readTLVBatch(&wire, 65535, func(packet []byte) error {
		got = append(got, append([]byte(nil), packet...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(packets) {
		t.Fatalf("got %d packets", len(got))
	}
	for i := range packets {
		if !bytes.Equal(got[i], packets[i]) {
			t.Fatalf("packet %d = %q", i, got[i])
		}
	}
}

func TestTLVLengthBoundaries(t *testing.T) {
	max := bytes.Repeat([]byte{1}, 65535)
	var wire bytes.Buffer
	if _, err := writeTLVBatch(&wire, [][]byte{{}, max}); err != nil {
		t.Fatal(err)
	}
	count := 0
	if err := readTLVBatch(&wire, 65535, func(packet []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("delivered %d packets", count)
	}
	if _, err := writeTLVBatch(io.Discard, [][]byte{make([]byte, 65536)}); err == nil {
		t.Fatal("oversized packet accepted")
	}
}

func TestTLVRejectsTruncationAndConfiguredLimit(t *testing.T) {
	tests := []struct {
		name string
		wire []byte
		max  int
	}{
		{name: "header", wire: []byte{0}, max: 10},
		{name: "body", wire: []byte{0, 3, 1, 2}, max: 10},
		{name: "configured max", wire: []byte{0, 3, 1, 2, 3}, max: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := readTLVBatch(bytes.NewReader(tt.wire), tt.max, func([]byte) error { return nil }); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	want := errors.New("deliver")
	if err := readTLVBatch(bytes.NewReader([]byte{0, 1, 9}), 10, func([]byte) error { return want }); !errors.Is(err, want) {
		t.Fatalf("deliver error = %v", err)
	}
}

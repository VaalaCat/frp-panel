package ws

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const maxTLVPacketSize = int(^uint16(0))

func writeTLVBatch(dst io.Writer, packets [][]byte) (int64, error) {
	if dst == nil {
		return 0, errors.New("TLV writer is nil")
	}
	var written int64
	var header [2]byte
	for _, packet := range packets {
		if len(packet) > maxTLVPacketSize {
			return written, fmt.Errorf("TLV packet size %d exceeds %d", len(packet), maxTLVPacketSize)
		}
		binary.BigEndian.PutUint16(header[:], uint16(len(packet)))
		n, err := writeFull(dst, header[:])
		written += int64(n)
		if err != nil {
			return written, fmt.Errorf("write TLV header: %w", err)
		}
		n, err = writeFull(dst, packet)
		written += int64(n)
		if err != nil {
			return written, fmt.Errorf("write TLV payload: %w", err)
		}
	}
	return written, nil
}

func readTLVBatch(src io.Reader, maxPacketSize int, deliver func([]byte) error) error {
	if src == nil {
		return errors.New("TLV reader is nil")
	}
	if deliver == nil {
		return errors.New("TLV deliver callback is nil")
	}
	if maxPacketSize < 0 || maxPacketSize > maxTLVPacketSize {
		return fmt.Errorf("invalid TLV packet limit %d", maxPacketSize)
	}
	var header [2]byte
	for {
		_, err := io.ReadFull(src, header[:])
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read TLV header: %w", err)
		}
		size := int(binary.BigEndian.Uint16(header[:]))
		if size > maxPacketSize {
			return fmt.Errorf("TLV packet size %d exceeds configured limit %d", size, maxPacketSize)
		}
		packet := make([]byte, size)
		if _, err := io.ReadFull(src, packet); err != nil {
			return fmt.Errorf("read TLV payload: %w", err)
		}
		if err := deliver(packet); err != nil {
			return err
		}
	}
}

func writeFull(dst io.Writer, data []byte) (int, error) {
	total := 0
	for total < len(data) {
		n, err := dst.Write(data[total:])
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

package cloud

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mewkiz/flac"
)

const (
	rate        = 44_100
	channels    = 2
	frameBytes  = 4
	headerBytes = 44
)

func header(frames int64) []byte {
	data := uint32(frames * frameBytes)
	out := make([]byte, headerBytes)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], data+headerBytes-8)
	copy(out[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], channels)
	binary.LittleEndian.PutUint32(out[24:28], rate)
	binary.LittleEndian.PutUint32(out[28:32], rate*frameBytes)
	binary.LittleEndian.PutUint16(out[32:34], frameBytes)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], data)
	return out
}

func partFile(folder, name string) string {
	return filepath.Join(folder, name+".wav")
}

func createParts(folder string, names []string, frames int64) error {
	if frames <= 0 {
		return errors.New("the separator reported an empty song")
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		path := partFile(folder, name)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		_, err = f.Write(header(frames))
		if err == nil {
			err = f.Truncate(headerBytes + frames*frameBytes)
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func writeFrames(folder, name string, start int64, pcm []byte) error {
	f, err := os.OpenFile(partFile(folder, name), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteAt(pcm, headerBytes+start*frameBytes)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func decodeFLAC(data []byte) ([]byte, error) {
	stream, err := flac.New(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("a downloaded section could not be read: %w", err)
	}
	if stream.Info.NChannels != channels || stream.Info.BitsPerSample != 16 {
		return nil, errors.New("a downloaded section is not 16 bit stereo")
	}
	out := make([]byte, 0, int(stream.Info.NSamples)*frameBytes)
	for {
		frame, err := stream.ParseNext()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("a downloaded section is damaged: %w", err)
		}
		left, right := frame.Subframes[0].Samples, frame.Subframes[1].Samples
		for i := range int(frame.BlockSize) {
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(left[i])))
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(right[i])))
		}
	}
	return out, nil
}

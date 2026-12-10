package record

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func writeImageFixture(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// exifJPEG is a JPEG header carrying an EXIF orientation and a frame size.
func exifJPEG(order binary.AppendByteOrder, orientation uint16, width, height uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	if order == binary.LittleEndian {
		tiff = []byte("II\x2a\x00\x08\x00\x00\x00")
	}
	tiff = order.AppendUint16(tiff, 2)
	// A tag the reader skips, then the orientation.
	tiff = order.AppendUint16(order.AppendUint16(tiff, 0x010f), 2)
	tiff = order.AppendUint32(order.AppendUint32(tiff, 0), 0)
	tiff = order.AppendUint16(order.AppendUint16(tiff, 0x0112), 3)
	tiff = order.AppendUint16(order.AppendUint16(order.AppendUint32(tiff, 1), orientation), 0)
	tiff = order.AppendUint32(tiff, 0)
	exif := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xff, 0xd8}
	out = binary.BigEndian.AppendUint16(append(out, 0xff, 0xe1), uint16(len(exif)+2))
	out = append(out, exif...)
	frame := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16([]byte{8}, height), width)
	out = binary.BigEndian.AppendUint16(append(out, 0xff, 0xc0), uint16(len(frame)+2))
	return append(append(out, frame...), 0xff, 0xda)
}

func gifFixture(frames int) []byte {
	out := []byte("GIF89a")
	out = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(out, 300), 200)
	// A two-entry global colour table.
	out = append(out, 0x80, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff)
	for range frames {
		out = append(out, 0x21, 0xf9, 4, 0, 0, 0, 0, 0)
		out = append(out, 0x2c, 0, 0, 0, 0, 1, 0, 1, 0, 0, 2, 2, 0x4c, 0x01, 0)
	}
	return append(out, 0x3b)
}

// The header reader finds what the thumbnails need without decoding: the size
// that decides whether a picture already fits, the animation the viewer must
// keep, and the EXIF orientation a browser applies to a JPEG.
func TestReadImageHeader(t *testing.T) {
	webpVP8X := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00"), 0xb7, 0x0b, 0x00, 0xcf, 0x07, 0x00)
	for _, test := range []struct {
		name    string
		content []byte
		want    ImageHeader
	}{
		{"big-endian EXIF", exifJPEG(binary.BigEndian, 6, 4032, 3024), ImageHeader{Width: 4032, Height: 3024, Orientation: 6}},
		{"little-endian EXIF", exifJPEG(binary.LittleEndian, 8, 640, 480), ImageHeader{Width: 640, Height: 480, Orientation: 8}},
		{"still GIF", gifFixture(1), ImageHeader{Width: 300, Height: 200, Orientation: 1}},
		{"animated GIF", gifFixture(2), ImageHeader{Width: 300, Height: 200, Animated: true, Orientation: 1}},
		{"animated WebP", webpVP8X, ImageHeader{Width: 3000, Height: 2000, Animated: true, Orientation: 1}},
		{"unknown", []byte("plain text"), ImageHeader{Orientation: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := ReadImageHeader(writeImageFixture(t, "image", test.content)); got != test.want {
				t.Fatalf("header = %+v, want %+v", got, test.want)
			}
		})
	}
}

// A thumbnail turns an EXIF-rotated JPEG upright itself, with ffmpeg's own
// rotation off so no build rotates it twice, and lays every picture over black.
func TestThumbnailerAppliesOrientationAndBackground(t *testing.T) {
	input := writeImageFixture(t, "photo.jpg", exifJPEG(binary.BigEndian, 6, 4032, 3024))
	var calls atomic.Int32
	var args []string
	run := fakeFFmpeg(&calls, tinyJPEG, nil)
	thumbs := NewThumbnailer(t.TempDir(), func(ctx context.Context, given []string) error {
		args = given
		return run(ctx, given)
	}, 1)
	file, err := thumbs.Thumbnail(context.Background(), input, ThumbnailSource{AssetID: 3, Kind: "image", SizeBytes: 9, MtimeNs: 1})
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-noautorotate -i") || !strings.Contains(joined, "-vf transpose=1,scale=") ||
		!strings.Contains(joined, "lutrgb=r=0:g=0:b=0:a=255") {
		t.Fatalf("ffmpeg args = %q", joined)
	}
}

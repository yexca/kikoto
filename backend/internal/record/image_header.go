package record

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// ImageHeader is what the header of a raster image says about it, read
// without decoding any pixels. A zero Width or Height means the size was not
// read, as for a format the reader does not know.
type ImageHeader struct {
	// Width and Height are the stored pixel size, before any EXIF orientation.
	Width, Height int
	// Animated reports a GIF of more than one frame, an animated PNG, an
	// animated WebP, or an AVIF image sequence.
	Animated bool
	// Orientation is a JPEG's EXIF orientation, 1 to 8; 1 when it has none.
	Orientation int
}

// FitsBox reports an image whose size is known and already inside a square
// box of side box.
func (h ImageHeader) FitsBox(box int) bool {
	return h.Width > 0 && h.Height > 0 && h.Width <= box && h.Height <= box
}

// imageHeaderScanLimit bounds how far into a file the reader walks: the size,
// orientation, and animation of every format it reads are recorded before the
// first image data.
const imageHeaderScanLimit = 4 << 20

// AVIFBrands reports whether prefix, the start of a file, is an ISO-BMFF
// ftyp box whose major or compatible brands name an AVIF image (avif) or
// image sequence (avis). Other ftyp files, such as MP4 video or HEIC, name
// neither.
func AVIFBrands(prefix []byte) (image, sequence bool) {
	if len(prefix) < 16 || string(prefix[4:8]) != "ftyp" {
		return false, false
	}
	size := int(binary.BigEndian.Uint32(prefix[:4]))
	if size < 16 || size%4 != 0 || size > len(prefix) {
		return false, false
	}
	// The major brand, a minor version, then the compatible brands.
	for offset := 8; offset+4 <= size; offset += 4 {
		if offset == 12 {
			continue
		}
		switch string(prefix[offset : offset+4]) {
		case "avif":
			image = true
		case "avis":
			sequence = true
		}
	}
	return image, sequence
}

// ReadImageHeader reads the header of the JPEG, PNG, GIF, WebP, or BMP image
// at path, and whether an AVIF file is an image sequence; anything else, or a
// file it cannot read, gives a header with no size, no animation, and
// orientation 1.
func ReadImageHeader(path string) ImageHeader {
	header := ImageHeader{Orientation: 1}
	file, err := os.Open(path)
	if err != nil {
		return header
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(io.LimitReader(file, imageHeaderScanLimit))
	prefix, _ := reader.Peek(512)
	if _, sequence := AVIFBrands(prefix); sequence {
		// An AVIF's size is in a meta box this reader leaves to ffmpeg.
		header.Animated = true
		return header
	}
	signature, _ := reader.Peek(16)
	switch {
	case bytes.HasPrefix(signature, []byte{0xff, 0xd8, 0xff}):
		readJPEGHeader(reader, &header)
	case bytes.HasPrefix(signature, []byte("\x89PNG\r\n\x1a\n")):
		readPNGHeader(reader, &header)
	case bytes.HasPrefix(signature, []byte("GIF87a")) || bytes.HasPrefix(signature, []byte("GIF89a")):
		readGIFHeader(reader, &header)
	case len(signature) >= 12 && bytes.Equal(signature[:4], []byte("RIFF")) && bytes.Equal(signature[8:12], []byte("WEBP")):
		readWebPHeader(reader, &header)
	case bytes.HasPrefix(signature, []byte("BM")):
		readBMPHeader(reader, &header)
	}
	return header
}

func readJPEGHeader(reader *bufio.Reader, header *ImageHeader) {
	if _, err := reader.Discard(2); err != nil {
		return
	}
	for {
		marker, err := jpegMarker(reader)
		if err != nil || marker == 0xd9 || marker == 0xda {
			return
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		var length [2]byte
		if _, err := io.ReadFull(reader, length[:]); err != nil {
			return
		}
		size := int(binary.BigEndian.Uint16(length[:])) - 2
		if size < 0 {
			return
		}
		switch {
		case marker == 0xe1 && header.Orientation == 1:
			segment := make([]byte, size)
			if _, err := io.ReadFull(reader, segment); err != nil {
				return
			}
			header.Orientation = exifOrientation(segment)
			continue
		case marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc:
			// A start of frame: precision, then height and width.
			frame := make([]byte, min(size, 5))
			if _, err := io.ReadFull(reader, frame); err != nil || len(frame) < 5 {
				return
			}
			header.Height = int(binary.BigEndian.Uint16(frame[1:3]))
			header.Width = int(binary.BigEndian.Uint16(frame[3:5]))
			// EXIF comes before the frame, so nothing further is needed.
			return
		}
		if _, err := reader.Discard(size); err != nil {
			return
		}
	}
}

// jpegMarker reads the next marker byte, skipping fill bytes.
func jpegMarker(reader *bufio.Reader) (byte, error) {
	prefix, err := reader.ReadByte()
	if err != nil {
		return 0, err
	}
	if prefix != 0xff {
		return 0, io.ErrUnexpectedEOF
	}
	for {
		marker, err := reader.ReadByte()
		if err != nil || marker != 0xff {
			return marker, err
		}
	}
}

// exifOrientation reads the orientation tag of IFD0 from an APP1 segment.
func exifOrientation(segment []byte) int {
	tiff, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00"))
	if !ok || len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	offset := int(order.Uint32(tiff[4:8]))
	if offset < 8 || offset+2 > len(tiff) {
		return 1
	}
	entries := int(order.Uint16(tiff[offset : offset+2]))
	for index := range entries {
		entry := offset + 2 + index*12
		if entry+12 > len(tiff) {
			return 1
		}
		if order.Uint16(tiff[entry:entry+2]) != 0x0112 || order.Uint16(tiff[entry+2:entry+4]) != 3 {
			continue
		}
		if value := int(order.Uint16(tiff[entry+8 : entry+10])); value >= 1 && value <= 8 {
			return value
		}
		return 1
	}
	return 1
}

func readPNGHeader(reader *bufio.Reader, header *ImageHeader) {
	if _, err := reader.Discard(8); err != nil {
		return
	}
	for {
		var chunk [8]byte
		if _, err := io.ReadFull(reader, chunk[:]); err != nil {
			return
		}
		length := int(binary.BigEndian.Uint32(chunk[:4]))
		switch string(chunk[4:8]) {
		case "IHDR":
			var size [8]byte
			if length < 8 {
				return
			}
			if _, err := io.ReadFull(reader, size[:]); err != nil {
				return
			}
			header.Width = int(binary.BigEndian.Uint32(size[:4]))
			header.Height = int(binary.BigEndian.Uint32(size[4:]))
			length -= 8
		case "acTL":
			// An animated PNG declares its animation before its first image data.
			header.Animated = true
			return
		case "IDAT", "IEND":
			return
		}
		if length < 0 {
			return
		}
		if _, err := reader.Discard(length + 4); err != nil {
			return
		}
	}
}

func readGIFHeader(reader *bufio.Reader, header *ImageHeader) {
	var screen [13]byte
	if _, err := io.ReadFull(reader, screen[:]); err != nil {
		return
	}
	header.Width = int(binary.LittleEndian.Uint16(screen[6:8]))
	header.Height = int(binary.LittleEndian.Uint16(screen[8:10]))
	if screen[10]&0x80 != 0 {
		if _, err := reader.Discard(3 << (int(screen[10]&0x07) + 1)); err != nil {
			return
		}
	}
	frames := 0
	for {
		introducer, err := reader.ReadByte()
		if err != nil {
			return
		}
		switch introducer {
		case 0x21:
			if _, err := reader.Discard(1); err != nil || skipGIFSubBlocks(reader) != nil {
				return
			}
		case 0x2c:
			frames++
			if frames > 1 {
				header.Animated = true
				return
			}
			var descriptor [9]byte
			if _, err := io.ReadFull(reader, descriptor[:]); err != nil {
				return
			}
			if descriptor[8]&0x80 != 0 {
				if _, err := reader.Discard(3 << (int(descriptor[8]&0x07) + 1)); err != nil {
					return
				}
			}
			// The LZW minimum code size, then the image data.
			if _, err := reader.Discard(1); err != nil || skipGIFSubBlocks(reader) != nil {
				return
			}
		default:
			return
		}
	}
}

func skipGIFSubBlocks(reader *bufio.Reader) error {
	for {
		size, err := reader.ReadByte()
		if err != nil {
			return err
		}
		if size == 0 {
			return nil
		}
		if _, err := reader.Discard(int(size)); err != nil {
			return err
		}
	}
}

func readWebPHeader(reader *bufio.Reader, header *ImageHeader) {
	var head [30]byte
	n, _ := io.ReadFull(reader, head[:])
	if n < 20 {
		return
	}
	switch string(head[12:16]) {
	case "VP8X":
		if n < 30 {
			return
		}
		header.Animated = head[20]&0x02 != 0
		header.Width = int(uint32(head[24])|uint32(head[25])<<8|uint32(head[26])<<16) + 1
		header.Height = int(uint32(head[27])|uint32(head[28])<<8|uint32(head[29])<<16) + 1
	case "VP8 ":
		// A key frame: a 3-byte tag, the start code, then 14-bit sizes.
		if n < 30 || !bytes.Equal(head[23:26], []byte{0x9d, 0x01, 0x2a}) {
			return
		}
		header.Width = int(binary.LittleEndian.Uint16(head[26:28]) & 0x3fff)
		header.Height = int(binary.LittleEndian.Uint16(head[28:30]) & 0x3fff)
	case "VP8L":
		if n < 25 || head[20] != 0x2f {
			return
		}
		bits := binary.LittleEndian.Uint32(head[21:25])
		header.Width = int(bits&0x3fff) + 1
		header.Height = int(bits>>14&0x3fff) + 1
	}
}

func readBMPHeader(reader *bufio.Reader, header *ImageHeader) {
	var head [26]byte
	if _, err := io.ReadFull(reader, head[:]); err != nil {
		return
	}
	if binary.LittleEndian.Uint32(head[14:18]) < 40 {
		return
	}
	width := int32(binary.LittleEndian.Uint32(head[18:22]))
	height := int32(binary.LittleEndian.Uint32(head[22:26]))
	if height < 0 {
		height = -height
	}
	if width > 0 && height > 0 {
		header.Width, header.Height = int(width), int(height)
	}
}

// ValidateImageFile accepts the passive raster formats that the record API
// serves inline. Classification remains extension-based for discovery, but a
// file must carry the matching container signature before it is rendered as
// artwork or an image preview.
func ValidateImageFile(path, mimeType string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	buf = buf[:n]
	valid := false
	switch mimeType {
	case "image/jpeg":
		valid = len(buf) >= 3 && buf[0] == 0xff && buf[1] == 0xd8 && buf[2] == 0xff
	case "image/png":
		valid = len(buf) >= 8 && string(buf[:8]) == "\x89PNG\r\n\x1a\n"
	case "image/webp":
		valid = len(buf) >= 12 && string(buf[:4]) == "RIFF" && string(buf[8:12]) == "WEBP"
	case "image/avif":
		image, sequence := AVIFBrands(buf)
		valid = image || sequence
	}
	if !valid {
		return errors.New("record image signature does not match its declared type")
	}
	return nil
}

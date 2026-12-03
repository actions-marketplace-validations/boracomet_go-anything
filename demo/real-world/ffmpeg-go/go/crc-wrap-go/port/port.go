// Package port is the Go port of FFmpeg's libavutil/crc.c (n9.1: av_crc_init, av_crc_get_table,
// av_crc), behind the demo's wrappers oneshot_crc (a predefined CRC) and oneshot_crc_custom (a
// table built by av_crc_init). LGPL-2.1-or-later like the code it ports (Copyright (c) 2006
// Michael Niedermayer). Tables are built as av_crc_init builds them: the byte-at-a-time table,
// which gives the same CRC as the 1024-entry table av_crc reads four bytes at a time.
package port

// AVERROR(EINVAL) on the macOS the recording was made on.
const errInval = -22

// predefined are av_crc_get_table's CRCs, by AVCRCId: le, bits, poly.
var predefined = [8][3]uint32{
	{0, 8, 0x07},        // AV_CRC_8_ATM
	{0, 16, 0x8005},     // AV_CRC_16_ANSI
	{0, 16, 0x1021},     // AV_CRC_16_CCITT
	{0, 32, 0x04C11DB7}, // AV_CRC_32_IEEE
	{1, 32, 0xEDB88320}, // AV_CRC_32_IEEE_LE
	{1, 16, 0xA001},     // AV_CRC_16_ANSI_LE
	{0, 24, 0x864CFB},   // AV_CRC_24_IEEE
	{0, 8, 0x1D},        // AV_CRC_8_EBU
}

var tables [8]*[256]uint32

func bswap32(x uint32) uint32 {
	return x>>24 | (x>>8)&0xff00 | (x<<8)&0xff0000 | x<<24
}

// initTable is the first 256 entries of av_crc_init, or false when it returns AVERROR(EINVAL)
// for bits and poly.
func initTable(le bool, bitsN int32, poly uint32) (*[256]uint32, bool) {
	if bitsN < 8 || bitsN > 32 || int64(poly) >= int64(1)<<uint(bitsN) {
		return nil, false
	}
	t := new([256]uint32)
	for i := uint32(0); i < 256; i++ {
		var c uint32
		if le {
			c = i
			for j := 0; j < 8; j++ {
				c = (c >> 1) ^ (poly & -(c & 1))
			}
			t[i] = c
		} else {
			c = i << 24
			for j := 0; j < 8; j++ {
				c = (c << 1) ^ ((poly << uint(32-bitsN)) & uint32(int32(c)>>31))
			}
			t[i] = bswap32(c)
		}
	}
	return t, true
}

func crc(t *[256]uint32, c uint32, buf []byte) uint32 {
	for _, b := range buf {
		c = t[byte(c)^b] ^ (c >> 8)
	}
	return c
}

// OneshotCrc is av_crc(av_crc_get_table(id), crc, buf, len) for the eight predefined ids, and 0
// for another id.
func OneshotCrc(id int64, c int64, buf []byte) (int64, error) {
	i := int32(id)
	if uint32(i) >= uint32(len(predefined)) {
		// av_crc_get_table returns NULL: the wrapper answers 0.
		return 0, nil
	}
	p := predefined[i]
	if tables[i] == nil {
		tables[i], _ = initTable(p[0] == 1, int32(p[1]), p[2])
	}
	return int64(crc(tables[i], uint32(c), buf)), nil
}

// OneshotCrcCustom builds a table of tableSize entries (257 or 1024; any other is refused) with
// av_crc_init and runs av_crc with it; av_crc_init's error when it fails.
func OneshotCrcCustom(le int64, bits int64, poly int64, tableSize int64, c int64, buf []byte) (int64, error) {
	ts := int32(tableSize)
	if ts != 257 && ts != 1024 {
		return errInval, nil
	}
	t, ok := initTable(int32(le) != 0, int32(bits), uint32(poly))
	if !ok {
		return errInval, nil
	}
	return int64(crc(t, uint32(c), buf)), nil
}

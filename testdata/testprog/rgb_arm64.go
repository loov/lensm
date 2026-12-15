package main

// splitRGB separates eight interleaved pixels into three color planes.
func splitRGB(pixels *[24]byte, channels *[3][8]byte)

func init() {
	var pixels [24]byte
	for i := range pixels {
		pixels[i] = byte(i)
	}
	var channels [3][8]byte
	splitRGB(&pixels, &channels)
	for i, v := range pixels {
		if channels[i%3][i/3] != v {
			panic("splitRGB changed a channel")
		}
	}
}

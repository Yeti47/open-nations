package main

// appendTyped adds typed characters to an original single-byte text field
// (city rename, save name). Original strings are Windows-1252 bytes: the
// fonts index glyphs by byte and the save stores the bytes as they are, so
// U+0020..U+00FF become one byte each (Latin-1 agrees with Windows-1252 on
// that range except 0x80..0x9F, which no keyboard types). Other runes are
// dropped. max is the field's byte limit.
func appendTyped(text string, runes []rune, max int) string {
	b := []byte(text)
	for _, r := range runes {
		if r >= 0x20 && r <= 0xFF && r != 0x7F && len(b) < max {
			b = append(b, byte(r))
		}
	}
	return string(b)
}

package pack

import "fmt"

// cp1252High are the Windows-1252 characters of bytes 0x80..0x9F; 0 marks
// the five undefined bytes.
var cp1252High = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// ToCP1252 converts UTF-8 text to the original's single-byte encoding. A
// character Windows-1252 cannot hold is an error.
func ToCP1252(s string) (string, error) {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r == '�':
			return "", fmt.Errorf("text %q is not valid UTF-8", s)
		case r < 0x80 || r >= 0xA0 && r <= 0xFF:
			b = append(b, byte(r))
		default:
			c, ok := cp1252Byte(r)
			if !ok {
				return "", fmt.Errorf("character %q cannot be shown in the game's Windows-1252 text", r)
			}
			b = append(b, c)
		}
	}
	return string(b), nil
}

// DisplayText is ToCP1252 with '?' for characters it cannot hold, for
// showing pack metadata in the menu.
func DisplayText(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80 || r >= 0xA0 && r <= 0xFF:
			b = append(b, byte(r))
		default:
			c, ok := cp1252Byte(r)
			if !ok {
				c = '?'
			}
			b = append(b, c)
		}
	}
	return string(b)
}

func cp1252Byte(r rune) (byte, bool) {
	for i, c := range cp1252High {
		if c != 0 && c == r {
			return byte(0x80 + i), true
		}
	}
	return 0, false
}

// FromCP1252 converts the original's single-byte text to UTF-8 (the five
// undefined bytes become U+FFFD).
func FromCP1252(s string) string {
	r := make([]rune, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 0x80 && c < 0xA0:
			if cp1252High[c-0x80] == 0 {
				r = append(r, 0xFFFD)
			} else {
				r = append(r, cp1252High[c-0x80])
			}
		default:
			r = append(r, rune(c))
		}
	}
	return string(r)
}

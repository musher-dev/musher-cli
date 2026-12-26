package sqlitestore

import "strings"

// An order key is a word that sorts, byte by byte, where its item stands. There
// is always another between two of them, so a move writes one item and no other,
// and two machines can move different items without renumbering each other's.
//
// It is an integer, whose first letter gives its length, and then a fraction, in
// digits that sort as ASCII does. Adding at either end counts the integer up or
// down, so a key grows with the logarithm of the list and not with the list. The
// scheme is the one of "Realtime editing of ordered sequences" and the
// fractional-indexing libraries.

const (
	digits    = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	firstKey  = "a0"
	lastDigit = "z"
	zeroDigit = "0"
)

// keyBetween makes a key after low and before high. Either may be empty, for the
// end of the list.
func keyBetween(low, high string) string {
	switch {
	case low == "" && high == "":
		return firstKey
	case low == "":
		whole, fraction := splitKey(high)
		if fraction != "" {
			return whole
		}

		if lower, ok := countDown(whole); ok {
			return lower
		}

		return whole + between("", fraction)
	case high == "":
		whole, fraction := splitKey(low)
		if higher, ok := countUp(whole); ok {
			return higher
		}

		return whole + between(fraction, "")
	}

	lowWhole, lowFraction := splitKey(low)
	highWhole, highFraction := splitKey(high)

	if lowWhole == highWhole {
		return lowWhole + between(lowFraction, highFraction)
	}

	if next, ok := countUp(lowWhole); ok && next < high {
		return next
	}

	return lowWhole + between(lowFraction, "")
}

// splitKey parts a key into its integer and its fraction.
func splitKey(key string) (whole, fraction string) {
	head := key[0]
	length := int('Z'-head) + 2

	if head >= 'a' {
		length = int(head-'a') + 2
	}

	return key[:length], key[length:]
}

// countUp adds one to an integer. It cannot when it is the largest there is.
func countUp(whole string) (next string, ok bool) {
	head, body := whole[0], []byte(whole[1:])

	for i := len(body) - 1; i >= 0; i-- {
		if body[i] != lastDigit[0] {
			body[i] = digits[strings.IndexByte(digits, body[i])+1]

			return string(head) + string(body), true
		}

		body[i] = zeroDigit[0]
	}

	switch {
	case head == 'z':
		return "", false
	case head == 'Z':
		return firstKey, true
	case head > 'Z':
		return string(head+1) + string(body) + zeroDigit, true
	default:
		return string(head+1) + string(body[1:]), true
	}
}

// countDown takes one from an integer. It cannot when it is the smallest there
// is.
func countDown(whole string) (previous string, ok bool) {
	head, body := whole[0], []byte(whole[1:])

	for i := len(body) - 1; i >= 0; i-- {
		if body[i] != zeroDigit[0] {
			body[i] = digits[strings.IndexByte(digits, body[i])-1]

			return string(head) + string(body), true
		}

		body[i] = lastDigit[0]
	}

	switch {
	case head == 'A':
		return "", false
	case head == 'a':
		return "Z" + lastDigit, true
	case head > 'a':
		return string(head-1) + string(body[1:]), true
	default:
		return string(head-1) + string(body) + lastDigit, true
	}
}

// between makes a fraction after low and before high, with no zero at its end:
// nothing would fit before one. An empty high is above every fraction.
func between(low, high string) string {
	if high != "" {
		same := 0
		for same < len(high) && digitAt(low, same) == high[same] {
			same++
		}

		if same > 0 {
			return high[:same] + between(low[min(same, len(low)):], high[same:])
		}
	}

	lowDigit := strings.IndexByte(digits, digitAt(low, 0))
	highDigit := len(digits)

	if high != "" {
		highDigit = strings.IndexByte(digits, high[0])
	}

	switch {
	case highDigit-lowDigit > 1:
		return string(digits[(lowDigit+highDigit+1)/2])
	case len(high) > 1:
		return high[:1]
	default:
		return string(digits[lowDigit]) + between(low[min(1, len(low)):], "")
	}
}

func digitAt(fraction string, index int) byte {
	if index < len(fraction) {
		return fraction[index]
	}

	return zeroDigit[0]
}

package rails

import (
	"fmt"
	"strconv"
	"strings"
)

// Merchant QR codes, in the EMVCo layout Tanzania's TANQR follows: fields
// of an ID, a two-digit length and a value, ending in a CRC. BOT's app
// reads the merchant number from field 26 and pays it as the MERCHANT
// biller; field 54, when there, fixes the amount.

// TANQRGUID marks a merchant account as BOT's, inside field 26.
const TANQRGUID = "tz.co.bot.merchant"

func tlv(id, value string) string { return fmt.Sprintf("%s%02d%s", id, len(value), value) }

// crc16 is CRC-16/CCITT-FALSE: polynomial 0x1021, starting from 0xFFFF,
// as EMVCo asks.
func crc16(data string) uint16 {
	crc := uint16(0xFFFF)
	for i := 0; i < len(data); i++ {
		crc ^= uint16(data[i]) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// MerchantQR is the payload of a merchant's QR code. amount is in minor
// units; 0 leaves it to the customer.
func MerchantQR(merchant, name, city string, amount int64) string {
	clip := func(s string, n int) string {
		if len(s) > n {
			return strings.TrimSpace(s[:n])
		}
		return s
	}
	var b strings.Builder
	b.WriteString(tlv("00", "01"))
	if amount > 0 {
		b.WriteString(tlv("01", "12")) // dynamic: for one payment
	} else {
		b.WriteString(tlv("01", "11")) // static: printed at the till
	}
	b.WriteString(tlv("26", tlv("00", TANQRGUID)+tlv("01", merchant)))
	b.WriteString(tlv("52", "5812"))
	b.WriteString(tlv("53", "834")) // TZS
	if amount > 0 {
		b.WriteString(tlv("54", strconv.FormatInt(amount/100, 10)))
	}
	b.WriteString(tlv("58", "TZ"))
	b.WriteString(tlv("59", clip(name, 25)))
	b.WriteString(tlv("60", clip(city, 15)))
	b.WriteString("6304")
	return b.String() + fmt.Sprintf("%04X", crc16(b.String()))
}

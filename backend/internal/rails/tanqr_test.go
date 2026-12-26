package rails

import (
	"strings"
	"testing"
)

func TestCRC16(t *testing.T) {
	// CRC-16/CCITT-FALSE's check value.
	if got := crc16("123456789"); got != 0x29B1 {
		t.Errorf("crc16 = %04X, want 29B1", got)
	}
}

func TestMerchantQR(t *testing.T) {
	static := MerchantQR("123456", "Mama Ntilie Kitchen", "Dar es Salaam", 0)
	want := "000201010211" + "2632" + "0018tz.co.bot.merchant" + "0106123456" + "52045812" + "5303834" +
		"5802TZ" + "5919Mama Ntilie Kitchen" + "6013Dar es Salaam" + "6304"
	if !strings.HasPrefix(static, want) || len(static) != len(want)+4 {
		t.Errorf("static = %s", static)
	}
	if crc := static[len(static)-4:]; crc != strings.ToUpper(crc) {
		t.Errorf("crc %s", crc)
	}
	fixed := MerchantQR("654321", "A very long shop name that goes on", "Dar es Salaam", 3_500_000)
	if !strings.Contains(fixed, "010212") || !strings.Contains(fixed, "540535000") ||
		!strings.Contains(fixed, "5925A very long shop name tha") {
		t.Errorf("fixed = %s", fixed)
	}
}

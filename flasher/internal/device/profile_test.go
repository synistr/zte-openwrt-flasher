package device

import (
	"slices"
	"testing"
)

func TestProfilesHaveExactDistinctLayouts(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Profiles() {
		count, wantTotal, rootfsSize := 20, ExpectedTotalBytes, RootfsSize
		if p.ID == MF297D {
			count, wantTotal, rootfsSize = 25, 256<<20, 0x3a00000 // the whole flash chip
		}
		if seen[p.ID] || p.ID == "" || len(p.Partitions) != count {
			t.Fatalf("invalid profile %q with %d partitions", p.ID, len(p.Partitions))
		}
		seen[p.ID] = true
		var total int64
		for i, part := range p.Partitions {
			if part.Index != i || part.MTD == "" || part.File == "" || part.ExpectedSize <= 0 {
				t.Fatalf("%s partition %d invalid: %+v", p.ID, i, part)
			}
			total += part.ExpectedSize
		}
		if total != wantTotal || p.TotalBytes() != wantTotal {
			t.Fatalf("%s total=%d want %d", p.ID, total, wantTotal)
		}
		root := p.Partitions[p.RootfsMTD]
		if root.ExpectedName != "rootfs" || root.ExpectedSize != rootfsSize || p.Size(p.RootfsMTD) != rootfsSize || !root.IsNAND {
			t.Fatalf("%s rootfs mismatch: %+v", p.ID, root)
		}
		if p.Partitions[p.ARTMTD].ExpectedName != "0:ART" || p.Partitions[p.UBootMTD].ExpectedName != "0:APPSBL" {
			t.Fatalf("%s critical role mismatch", p.ID)
		}
		for mtd, name := range map[int]string{p.MacMTD: "mac", p.ConfigMTD: "cfg-param", p.WebMTD: "web"} {
			if p.Partitions[mtd].ExpectedName != name {
				t.Fatalf("%s mtd%d is not %s", p.ID, mtd, name)
			}
		}
		for _, off := range slices.Concat(p.ARTOffsets...) {
			if int64(off)+256 > p.Size(p.ARTMTD) {
				t.Fatalf("%s calibration offset 0x%x is outside its partition", p.ID, off)
			}
		}
		if len(p.ARTOffsets) == 0 || p.UBootVersion == "" {
			t.Fatalf("%s has no backup checks", p.ID)
		}
	}
}

func TestProfileLookup(t *testing.T) {
	for _, id := range []string{MF289F, MF286D, MF297D} {
		p, ok := ByID(id)
		if !ok {
			t.Fatal(id)
		}
		if q, ok := ByOpenWrtBoard(p.OpenWrtBoard); !ok || q.ID != id {
			t.Fatalf("board lookup for %s failed", id)
		}
		if q, ok := ByOpenWrtBoard(p.OpenWrtProfile); !ok || q.ID != id {
			t.Fatalf("profile lookup for %s failed", id)
		}
		if q, ok := ByStockFirmware(p.StockFirmware); !ok || q.ID != id {
			t.Fatalf("firmware lookup for %s failed", id)
		}
		for _, fw := range p.TestedFirmwares {
			if q, ok := ByStockFirmware(fw); !ok || q.ID != id {
				t.Fatalf("tested firmware lookup for %s (%s) failed", id, fw)
			}
		}
	}
	if q, ok := ByStockFirmware("CR_VDFDEMF289FV1.0.0B11"); !ok || q.ID != MF289F {
		t.Fatalf("expected Vodafone DE B11 to match MF289F, got %+v ok=%v", q, ok)
	}
	if q, ok := ByStockFirmware("CR_TIMITMF286DV1.0.0B14"); !ok || q.ID != MF286D {
		t.Fatalf("expected TIM IT B14 to match MF286D, got %+v ok=%v", q, ok)
	}
	if _, ok := ByStockFirmware(""); ok {
		t.Fatal("empty firmware matched a profile")
	}
}

func TestCheckStockModel(t *testing.T) {
	for _, p := range Profiles() {
		other := MF289F
		if p.ID == MF289F {
			other = MF286D
		}
		for _, tc := range []struct {
			id, firmware string
			mismatch     bool
		}{
			{"", "", false}, {"", "unknown carrier", false}, {p.ID, p.StockFirmware, false},
			{other, "unrecognized", true}, {other, p.StockFirmware, true},
		} {
			if err := CheckStockModel(p.ID, tc.id, tc.firmware); (err != nil) != tc.mismatch {
				t.Errorf("selected %s, %+v: %v", p.ID, tc, err)
			}
		}
		for _, fw := range p.TestedFirmwares {
			if err := CheckStockModel(p.ID, "", fw); err != nil {
				t.Errorf("rejected tested firmware %s for %s: %v", fw, p.ID, err)
			}
			if err := CheckStockModel(other, "", fw); err == nil {
				t.Errorf("accepted tested firmware %s of %s as %s", fw, p.ID, other)
			}
		}
	}
}

package exporter

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ragiljarvis-max/pkm-detail/importer"
	"github.com/xuri/excelize/v2"
)

// mkItem item sintetis dengan transaksi issuing dari Ref IO + tanggal tertentu.
func mkItem(code, name, subIO, lot, beg string, txs [][3]string) *importer.Item {
	it := &importer.Item{Code: code, Name: name, SubIo: subIO, Lot: lot, Uom: "KG", BegBal: beg}
	for _, t := range txs {
		cells := make([]string, len(importer.Columns))
		cells[0], cells[1], cells[2], cells[4], cells[5] = code, name, subIO, lot, "KG"
		cells[9] = t[0]  // Qty Issuing
		cells[10] = t[1] // Transaction Date
		cells[15] = t[2] // Ref IO
		it.Trans = append(it.Trans, importer.Trans{
			RefIO:  t[2],
			Cells:  cells,
			QtyOut: importer.ParseNum(t[0]),
		})
	}
	return it
}

func TestRekapIssuingOnlyByRefIO(t *testing.T) {
	it := mkItem("RMB.TEST.A", "TEST A", "PKM-RM", "", "100", [][3]string{
		{"10", "2026-11-02", "PK3"},
		{"5", "2026-11-02", "PK7"},
		{"3", "2026-11-03", "PK2"},
	})
	// Transaksi penerimaan (Qty Received) tidak boleh ikut rekap.
	in := make([]string, len(importer.Columns))
	in[8] = "999"
	in[10] = "2026-11-02"
	in[15] = "PK3"
	it.Trans = append(it.Trans, importer.Trans{RefIO: "PK3", Cells: in, QtyIn: 999})

	a := collectAgg(nil, []*importer.Item{it}, Options{})
	if len(a.Rows) != 1 {
		t.Fatalf("rows = %d, mau 1", len(a.Rows))
	}
	r := a.Rows[0]
	if r.RM[0] != 13 {
		t.Errorf("RM1 issuing = %v, mau 13 (10+3, tanpa penerimaan 999)", r.RM[0])
	}
	if r.RM[1] != 5 {
		t.Errorf("RM2 issuing = %v, mau 5", r.RM[1])
	}
	if r.Days["2026-11-02"][0] != 10 || r.Days["2026-11-02"][1] != 5 {
		t.Errorf("hari 2026-11-02 = %v, mau [10,5]", r.Days["2026-11-02"])
	}
}

func TestTransactionDateKey(t *testing.T) {
	cases := map[string]string{
		"2026-11-02":       "2026-11-02",
		"2026-11-02 13:45": "2026-11-02",
		"46085":            "2026-03-04", // serial Excel (epoch 1899-12-30)
		"02-11-2026":       "2026-11-02",
		"2-November-2026":  "2026-11-02",
		"2 November 2026":  "2026-11-02",
		"":                 "",
		"ngawur":           "",
	}
	for in, want := range cases {
		if got := importer.TransactionDateKey(in); got != want {
			t.Errorf("TransactionDateKey(%q) = %q, mau %q", in, got, want)
		}
	}
}

func TestExcludeCodesDefault(t *testing.T) {
	cases := []struct {
		code string
		want bool
	}{
		{"RMB.WATERGLS.BE50", true},
		{"RMB.WATERGLS.BE51", true},
		{"RMB.WATERGLS.BE5", false}, // "BE5" bukan awalan "BE50"
		{"RMB.WATERGLS.BE60", false},
		{"RMB.BODY0000.AFALPUTIH", true},
		{"RMB.BODY0000.AFALPUTIHX", true},  // prefix juga cocok
		{"RMB.BODY0000.AFAL", false},       // entri bukan "AFAL" → tidak ikut buang
		{"RMB.BODY0000.PECAH SF DF", true}, // spasi diabaikan
		{"RMB.BODY0000.PECAHSFDF", true},
		{"RMB.BODY0000.PECAH SF", false},
		{"RMB.TEST.OTHER", false},
	}
	for _, c := range cases {
		if got := codeExcluded(c.code, DefaultExcludeCodes); got != c.want {
			t.Errorf("codeExcluded(%q) = %v, mau %v", c.code, got, c.want)
		}
	}
	// Opsi aktif → item hilang dari rekap.
	it := mkItem("RMB.BODY0000.AFALPUTIH", "AFAL PUTIH", "PKM-RM", "", "0",
		[][3]string{{"7", "2026-11-02", "PK3"}})
	a := collectAgg(nil, []*importer.Item{it}, Options{ExcludeCodes: DefaultExcludeCodes})
	if len(a.Rows) != 0 {
		t.Errorf("item ter-exclude masih muncul di rekap: %d baris", len(a.Rows))
	}
}

func TestRataRata(t *testing.T) {
	it := mkItem("RMB.TEST.B", "TEST B", "PKM-RM", "", "50", [][3]string{
		{"10", "2026-11-02", "PK3"},
		{"10", "2026-11-02", "PK3"},
		{"20", "2026-11-03", "PK7"},
	})
	a := collectAgg(nil, []*importer.Item{it}, Options{})
	r := a.Rows[0]
	if r.RM[0] != 20 || r.ActiveDays[0] != 1 || r.avg(0) != 20 {
		t.Errorf("RM1: total=%v hari=%d rata=%v, mau 20/1/20", r.RM[0], r.ActiveDays[0], r.avg(0))
	}
	if r.RM[1] != 20 || r.ActiveDays[1] != 1 || r.avg(1) != 20 {
		t.Errorf("RM2: total=%v hari=%d rata=%v, mau 20/1/20", r.RM[1], r.ActiveDays[1], r.avg(1))
	}
	// Tanpa issuing → rata² 0 (tidak ada #DIV/0).
	empty := &aggRow{Days: map[string][2]float64{}, BegBal: 5}
	if empty.avg(0) != 0 {
		t.Errorf("avg tanpa hari aktif = %v, mau 0", empty.avg(0))
	}
	if len(a.Rows) != 1 {
		t.Fatalf("rows = %d", len(a.Rows))
	}
}

func TestRekapLayout(t *testing.T) {
	rep, err := importer.LoadFile(filepath.Join("..", "excel", "PKM-DETAIL.xlsx"))
	if err != nil {
		t.Fatalf("load contoh: %v", err)
	}
	f, _, err := Build(rep, rep.Items, Options{
		ExcludeADZPH: true, ExcludeBPBPH: true, SkipNoTx: true, OnlyRMB: true, SplitRM: false,
		ExcludeCodes: DefaultExcludeCodes,
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer f.Close()

	type sc struct{ sheet, judul string }
	cases := []sc{
		{"Rekap Harian RM1 & RM2", "(RM 1 & RM 2)"},
		{"Rekap Harian RM1", "(RM 1)"},
		{"Rekap Harian RM2", "(RM 2)"},
		{"Rangkuman RM1 & RM2", "(RM 1 + RM 2)"},
		{"Rangkuman RM1", "(RM 1)"},
		{"Rangkuman RM2", "(RM 2)"},
	}
	for _, c := range cases {
		// Judul di baris 1, tanpa preamble laporan.
		if v, _ := f.GetCellValue(c.sheet, "A1"); !strings.Contains(v, c.judul) {
			t.Errorf("%s A1 = %q, mau memuat %q", c.sheet, v, c.judul)
		}
		for r := 1; r <= 20; r++ {
			if got, _ := f.GetCellValue(c.sheet, fmt.Sprintf("B%d", r)); got == "WAREHOUSE" {
				t.Errorf("%s memuat preamble WAREHOUSE di B%d", c.sheet, r)
			}
		}
		// Freeze hanya kolom A..C (Item Code/Name/Uom), tanpa baris.
		panes, err := f.GetPanes(c.sheet)
		if err != nil {
			t.Fatalf("%s panes: %v", c.sheet, err)
		}
		if !panes.Freeze || panes.XSplit != 3 || panes.YSplit != 1 {
			t.Errorf("%s: freeze = %+v, mau XSplit=3 YSplit=1 (kolom item + baris judul)", c.sheet, panes)
		}
		// Data mulai baris 3.
		if got, _ := f.GetCellValue(c.sheet, "A3"); got == "" {
			t.Errorf("%s A3 kosong", c.sheet)
		}
		for c2 := 0; c2 < 3; c2++ {
			col := colLetter(c2)
			w, _ := f.GetColWidth(c.sheet, col)
			if w < 9 {
				t.Errorf("%s %s width = %v (terlalu sempit)", c.sheet, col, w)
			}
		}
	}

	// Blok gabungan: 2 kolom per tanggal (RM 1, RM 2); blok tunggal: 1 kolom.
	if got, _ := f.GetCellValue("Rekap Harian RM1 & RM2", "D2"); !strings.HasSuffix(got, "RM 1") {
		t.Errorf("Rekap Harian RM1 & RM2 D2 = %q, mau '<tanggal> RM 1'", got)
	}
	if got, _ := f.GetCellValue("Rekap Harian RM1 & RM2", "E2"); !strings.HasSuffix(got, "RM 2") {
		t.Errorf("Rekap Harian RM1 & RM2 E2 = %q, mau '<tanggal> RM 2'", got)
	}
	if got, _ := f.GetCellValue("Rekap Harian RM1", "D2"); !strings.HasSuffix(got, "RM 1") {
		t.Errorf("Rekap Harian RM1 D2 = %q, mau '<tanggal> RM 1'", got)
	}
	if got, _ := f.GetCellValue("Rekap Harian RM2", "D2"); !strings.HasSuffix(got, "RM 2") {
		t.Errorf("Rekap Harian RM2 D2 = %q, mau '<tanggal> RM 2'", got)
	}

	// Excel Table per sheet rekap: nama kolom tidak boleh kosong / "ColumnN".
	for _, c := range cases[:3] {
		tbls, err := f.GetTables(c.sheet)
		if err != nil || len(tbls) != 1 {
			t.Errorf("%s: jumlah table = %d (err %v), mau 1", c.sheet, len(tbls), err)
			continue
		}
		for _, name := range tableColumnNames(t, f, c.sheet, tbls[0].Name) {
			if name == "" {
				t.Errorf("%s: nama kolom table kosong", c.sheet)
			}
			if s2 := strings.TrimPrefix(name, "Column"); s2 != name && allDigits(s2) {
				t.Errorf("%s: nama kolom = %q (Excel gagal baca header)", c.sheet, name)
			}
		}
	}

	// Sheet laporan (Sheet1 tanpa Split RM) juga autofit: kolom Qty tidak
	// sempit default (8.43 → angka "#####"), termasuk kolom >= AA.
	for _, sheet := range []string{"Sheet1"} {
		for c2 := 0; c2 < 14; c2++ {
			col := colLetter(c2)
			w, err := f.GetColWidth(sheet, col)
			if err != nil {
				t.Fatalf("%s width: %v", sheet, err)
			}
			if w < 9 {
				t.Errorf("%s %s width = %v (belum autofit)", sheet, col, w)
			}
		}
	}
}

// tableColumnNames membaca <tableColumns> dari XML table di dalam workbook.
func tableColumnNames(t *testing.T, f *excelize.File, sheet, tableName string) []string {
	t.Helper()
	raw, err := WriteBytes(f)
	if err != nil {
		t.Fatalf("write bytes: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	for _, n := range zr.File {
		if !strings.HasPrefix(n.Name, "xl/tables/") {
			continue
		}
		fh, err := n.Open()
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(fh)
		fh.Close()
		if !bytes.Contains(raw, []byte(`name="`+tableName+`"`)) {
			continue
		}
		var x struct {
			Cols []struct {
				Name string `xml:"name,attr"`
			} `xml:"tableColumns>tableColumn"`
		}
		if err := xml.Unmarshal(raw, &x); err != nil {
			t.Fatalf("parse %s: %v", n.Name, err)
		}
		out := make([]string, len(x.Cols))
		for i, c := range x.Cols {
			out[i] = c.Name
		}
		return out
	}
	t.Fatalf("table %s tidak ditemukan di workbook %s", tableName, sheet)
	return nil
}

// allDigits true bila s hanya berisi angka (penanda nama "ColumnN" Excel).
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func TestSheetNames(t *testing.T) {
	rep, err := importer.LoadFile(filepath.Join("..", "excel", "PKM-DETAIL.xlsx"))
	if err != nil {
		t.Fatalf("load contoh: %v", err)
	}
	f, _, err := Build(rep, rep.Items, Options{
		ExcludeADZPH: true, ExcludeBPBPH: true, SplitRM: true,
		ExcludeCodes: DefaultExcludeCodes,
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer f.Close()
	want := map[string]bool{"Global": true, "RM 1": true, "RM 2": true,
		"Rekap Harian RM1 & RM2": true, "Rekap Harian RM1": true, "Rekap Harian RM2": true,
		"Rangkuman RM1 & RM2": true, "Rangkuman RM1": true, "Rangkuman RM2": true}
	got := map[string]bool{}
	for _, s := range f.GetSheetList() {
		got[s] = true
	}
	for s := range want {
		if !got[s] {
			t.Errorf("sheet %q tidak ada; ada: %v", s, f.GetSheetList())
		}
	}
}

// mkReceiptItem item dengan transaksi penerimaan BPBPH (Qty Received).
func mkReceiptItem(code, name, beg string, txs [][4]string) *importer.Item {
	it := &importer.Item{Code: code, Name: name, SubIo: "PKM-RM", Uom: "KG", BegBal: beg}
	for _, t := range txs {
		cells := make([]string, len(importer.Columns))
		cells[0], cells[1], cells[5] = code, name, "KG"
		cells[8] = t[0]  // Qty Received
		cells[10] = t[1] // Transaction Date
		cells[11] = t[2] // Transaction Number
		it.Trans = append(it.Trans, importer.Trans{
			Cells: cells,
			QtyIn: importer.ParseNum(t[0]),
		})
	}
	return it
}

// Kolom Receiving WAJIB ikut dihitung di rekap saat BPBPH tidak dibuang, dan
// WAJIB hilang saat BPBPH dibuang (layout lama 14 kolom tetap utuh).
func TestReceivingToggle(t *testing.T) {
	it := mkReceiptItem("RMB.TEST.R", "TEST R", "0", [][4]string{
		{"100", "2026-11-02", "BPBPH-261102-000061"},
		{"50", "2026-11-03", "BPBPH-261103-000062"},
	})

	a := collectAgg(nil, []*importer.Item{it}, Options{ExcludeBPBPH: false})
	if len(a.Rows) != 1 {
		t.Fatalf("rows = %d, mau 1", len(a.Rows))
	}
	r := a.Rows[0]
	if r.RecvTotal != 150 {
		t.Errorf("RecvTotal = %v, mau 150", r.RecvTotal)
	}
	if r.RecvDays != 2 {
		t.Errorf("RecvDays = %d, mau 2", r.RecvDays)
	}
	if r.RM[0] != 0 || r.RM[1] != 0 {
		t.Errorf("receiving tidak boleh masuk issuing: RM = %v", r.RM)
	}
	if a.RecvTotal != 150 {
		t.Errorf("agg.RecvTotal = %v, mau 150", a.RecvTotal)
	}
	if len(a.Dates) != 2 {
		t.Errorf("Dates = %v, mau 2 tanggal dari receiving", a.Dates)
	}

	// BPBPH dibuang → tidak ada receiving sama sekali.
	b := collectAgg(nil, []*importer.Item{it}, Options{ExcludeBPBPH: true})
	if b.RecvTotal != 0 {
		t.Errorf("BPBPH dibuang tapi RecvTotal = %v", b.RecvTotal)
	}
}

// Layout: kolom "Receiving" hanya ada bila BPBPH tidak dibuang, dan dipasang
// tepat sesudah "Qty Issuing" di header transaksi semua sheet.
func TestReceivingColumn(in *testing.T) {
	rep, err := importer.LoadFile(filepath.Join("..", "excel", "PKM-DETAIL.xlsx"))
	if err != nil {
		in.Fatalf("load contoh: %v", err)
	}
	for _, keep := range []bool{true, false} {
		opts := Options{
			ExcludeADZPH: true, ExcludeBPBPH: !keep, SkipNoTx: true, OnlyRMB: true,
			SplitRM: true, ExcludeCodes: DefaultExcludeCodes,
		}
		f, _, err := Build(rep, rep.Items, opts)
		if err != nil {
			in.Fatalf("build: %v", err)
		}
		for _, sheet := range []string{"Global", "RM 1", "RM 2"} {
			hdr := 0
			for r := 1; r < 40 && hdr == 0; r++ {
				if v, _ := f.GetCellValue(sheet, fmt.Sprintf("A%d", r)); v == "Item Code" {
					if w, _ := f.GetCellValue(sheet, fmt.Sprintf("B%d", r)); w == "Item Name" {
						hdr = r
					}
				}
			}
			if hdr == 0 {
				in.Fatalf("%s: header transaksi tidak ditemukan", sheet)
			}
			issuing, _ := f.GetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(8), hdr))
			if issuing != "Qty Issuing" {
				in.Errorf("%s: kolom 8 = %q, mau 'Qty Issuing'", sheet, issuing)
			}
			next, _ := f.GetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(9), hdr))
			end, _ := f.GetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(blockWidth(opts)-1), hdr))
			if keep {
				if next != recvLabel {
					in.Errorf("%s: kolom 9 = %q, mau 'Receiving'", sheet, next)
				}
			} else {
				if next == recvLabel {
					in.Errorf("%s: BPBPH dibuang tapi kolom Receiving masih ada", sheet)
				}
				if next != "Transaction Date" {
					in.Errorf("%s: kolom 9 = %q, mau 'Transaction Date' (tanpa Receiving)", sheet, next)
				}
			}
			if end != "Ref IO" {
				in.Errorf("%s: kolom terakhir = %q, mau 'Ref IO'", sheet, end)
			}
			// Tabel Excel per blok harus mencakup lebar blok yang benar.
			tbls, err := f.GetTables(sheet)
			if err != nil || len(tbls) == 0 {
				in.Fatalf("%s tables: %v", sheet, err)
			}
			// Header rekap & rangkuman juga wajib memuat Receiving.
		}
		for _, sheet := range []string{"Rekap Harian RM1 & RM2", "Rekap Harian RM1",
			"Rekap Harian RM2", "Rangkuman RM1 & RM2", "Rangkuman RM1", "Rangkuman RM2"} {
			found := false
			for c := 0; c < 160 && !found; c++ {
				if v, _ := f.GetCellValue(sheet, fmt.Sprintf("%s2", colLetter(c))); strings.HasSuffix(v, "Receiving") && !strings.Contains(v, "Hari") && !strings.Contains(v, "Rata") {
					found = true
				}
			}
			if found != keep {
				in.Errorf("%s: kolom Receiving ada = %v, mau %v", sheet, found, keep)
			}
		}
		f.Close()
	}
}

// Kolom Return (ADZPH) perilakunya sama dengan Receiving (BPBPH): muncul hanya
// saat transaksinya diikutkan, dan terpisah dari issuing.
func TestReturnToggle(t *testing.T) {
	it := mkReceiptItem("RMB.TEST.AD", "TEST AD", "0", [][4]string{
		{"70", "2026-11-05", "ADZPH-261105-000001"},
		{"30", "2026-11-06", "ADZPH-261106-000002"},
	})

	a := collectAgg(nil, []*importer.Item{it}, Options{ExcludeADZPH: false, ExcludeBPBPH: true})
	if a.RetTotal != 100 {
		t.Errorf("RetTotal = %v, mau 100", a.RetTotal)
	}
	if a.Rows[0].RetDays != 2 {
		t.Errorf("RetDays = %d, mau 2", a.Rows[0].RetDays)
	}
	if a.DayRet["2026-11-05"] != 70 {
		t.Errorf("DayRet 11-05 = %v, mau 70", a.DayRet["2026-11-05"])
	}
	if a.RecvTotal != 0 {
		t.Errorf("ADZPH masuk ke Receiving (%v) — harus di Return", a.RecvTotal)
	}
	if a.Rows[0].RM[0] != 0 || a.Rows[0].RM[1] != 0 {
		t.Errorf("return tidak boleh masuk issuing")
	}

	// ADZPH dibuang → tidak ada return.
	b := collectAgg(nil, []*importer.Item{it}, Options{ExcludeADZPH: true, ExcludeBPBPH: true})
	if b.RetTotal != 0 {
		t.Errorf("ADZPH dibuang tapi RetTotal = %v", b.RetTotal)
	}
}

// Kombinasi opsi menentukan lebar blok: 14 dasar, +1 Receiving, +1 Return.
func TestBlockWidthMatrix(t *testing.T) {
	cases := []struct {
		adz, bpb bool
		want     int
	}{
		{true, true, 14},
		{false, true, 15},
		{true, false, 15},
		{false, false, 16},
	}
	for _, c := range cases {
		o := Options{ExcludeADZPH: c.adz, ExcludeBPBPH: c.bpb}
		if got := blockWidth(o); got != c.want {
			t.Errorf("ExcludeADZPH=%v ExcludeBPBPH=%v: width=%d, mau %d", c.adz, c.bpb, got, c.want)
		}
		h, pos := layoutHeader(o)
		if len(h) != c.want {
			t.Errorf("header=%d kolom, mau %d (%v)", len(h), c.want, h)
		}
		// Qty Issuing selalu di posisi 8, Receiving/Return sesudahnya.
		if pos[8] != 8 {
			t.Errorf("Qty Issuing bergeser ke %d", pos[8])
		}
		if last := h[len(h)-1]; last != "Ref IO" {
			t.Errorf("kolom terakhir = %q, mau Ref IO", last)
		}
	}
}

// ShowFormula: Saldo Akhir jadi rumus, Receiving/Return jadi penunjuk kolom.
func TestShowFormula(t *testing.T) {
	it := mkReceiptItem("RMB.TEST.F", "TEST F", "1000", [][4]string{
		{"500", "2026-11-02", "BPBPH-261102-000001"},
		{"200", "2026-11-02", "ADZPH-261102-000002"},
	})
	iss := make([]string, len(importer.Columns))
	iss[9] = "300"
	iss[10] = "2026-11-03"
	iss[15] = "PK3"
	it.Trans = append(it.Trans, importer.Trans{RefIO: "PK3", Cells: iss, QtyOut: 300})
	it.EndBal = "1400" // 1000 + 500 + 200 - 300

	f, _, err := Build(nil, []*importer.Item{it}, Options{
		ExcludeADZPH: false, ExcludeBPBPH: false, ShowFormula: true,
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer f.Close()

	// Tanpa rep (nil): baris 1 petunjuk, 2 kosong, 3 info item, 4 header,
	// 5 Saldo Awal, 6..8 transaksi, 9 Saldo Akhir.
	form, err := f.GetCellFormula("Sheet1", "H9")
	if err != nil {
		t.Fatalf("formula saldo akhir: %v", err)
	}
	if !strings.HasPrefix(form, "=H5+SUM(") {
		t.Errorf("formula Saldo Akhir = %q, mau diawali '=H5+SUM('", form)
	}
	if !strings.Contains(form, "-SUM(") {
		t.Errorf("formula Saldo Akhir tidak mengurangi issuing: %q", form)
	}
	// Receiving = kolom J (posisi 9), Return = kolom K (posisi 10).
	// Transaksi diurut Ref IO: BPBPH (Ref IO kosong) baris 6, ADZPH baris 7.
	for _, cell := range []string{"J6", "K7"} {
		got, _ := f.GetCellFormula("Sheet1", cell)
		if got == "" {
			t.Errorf("%s bukan rumus saat Show Formula aktif", cell)
		}
	}
	// Tanpa Show Formula: nilai biasa, tanpa rumus.
	g, _, err := Build(nil, []*importer.Item{it}, Options{
		ExcludeADZPH: false, ExcludeBPBPH: false,
	})
	if err != nil {
		t.Fatalf("build2: %v", err)
	}
	defer g.Close()
	if v, _ := g.GetCellFormula("Sheet1", "H9"); v != "" {
		t.Errorf("Show Formula nonaktif tapi H9 berisi rumus %q", v)
	}
}

// Format angka gaya Indonesia: kanonik + locale [$-421], 2 desimal.
func TestNumFmtIndonesian(t *testing.T) {
	if numFmt != "[$-421]#,##0.00" {
		t.Errorf("numFmt = %q, mau '[$-421]#,##0.00'", numFmt)
	}
	if numFmtInt != "[$-421]#,##0" {
		t.Errorf("numFmtInt = %q, mau '[$-421]#,##0'", numFmtInt)
	}
	// Jangan pernah menulis separator terbalik mentah (Excel salah tafsir).
	if strings.Contains(numFmt, "#.##0") {
		t.Errorf("numFmt memakai separator gaya Indonesia mentah: %q", numFmt)
	}
}

// sheetReceivingSum menjumlah isi kolom "Receiving" di satu sheet (0 bila
// kolom tidak ada). Dipakai untuk membuktikan kolom penerimaan terisi.
func sheetReceivingSum(t *testing.T, f *excelize.File, sheet string) float64 {
	t.Helper()
	rows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatalf("%s: %v", sheet, err)
	}
	col := -1
	var sum float64
	for _, row := range rows {
		if col < 0 {
			for i, c := range row {
				if c == recvLabel {
					col = i
					break
				}
			}
			continue
		}
		if col < len(row) {
			sum += importer.ParseNum(row[col])
		}
	}
	return sum
}

// Baris penerimaan BPBPH/ADZPH netral RM: kolom Receiving/Return tetap terisi
// di sheet RM 1 & RM 2 walau Ref IO penerimaan kosong. Item yang HANYA punya
// penerimaan tidak boleh ikut masuk sheet RM.
func TestRMReceiptRowsNeutral(t *testing.T) {
	recv := func(qty, num string) importer.Trans {
		cells := make([]string, len(importer.Columns))
		cells[8] = qty
		cells[10] = "2026-11-02"
		cells[11] = num
		return importer.Trans{Cells: cells, QtyIn: importer.ParseNum(qty)}
	}
	iss := func(qty, refIO string) importer.Trans {
		cells := make([]string, len(importer.Columns))
		cells[9] = qty
		cells[10] = "2026-11-03"
		cells[15] = refIO
		return importer.Trans{RefIO: refIO, Cells: cells, QtyOut: importer.ParseNum(qty)}
	}
	a := &importer.Item{Code: "RMB.TEST.NEUTRAL", Name: "NEUTRAL", SubIo: "PKM-RM", Uom: "KG", BegBal: "0",
		Trans: []importer.Trans{recv("100", "BPBPH-261102-000001"), iss("40", "PK3"), iss("10", "PK5")}}
	b := &importer.Item{Code: "RMB.TEST.RECEIPTONLY", Name: "ONLY RECEIPT", SubIo: "PKM-RM", Uom: "KG", BegBal: "0",
		Trans: []importer.Trans{recv("50", "BPBPH-261102-000002")}}

	f, _, err := Build(nil, []*importer.Item{a, b}, Options{
		ExcludeADZPH: true, ExcludeBPBPH: false,
		SplitRM: true, RM1: []string{"PK3"}, RM2: []string{"PK5"},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer f.Close()

	for sheet, want := range map[string]float64{"Global": 150, "RM 1": 100, "RM 2": 100} {
		if got := sheetReceivingSum(t, f, sheet); got != want {
			t.Errorf("%s: total Receiving = %v, mau %v", sheet, got, want)
		}
	}
	// Item tanpa transaksi RM tetap tidak muncul di sheet RM.
	for _, sheet := range []string{"RM 1", "RM 2"} {
		rows, _ := f.GetRows(sheet)
		for _, row := range rows {
			for _, c := range row {
				if c == "RMB.TEST.RECEIPTONLY" {
					t.Errorf("%s: item hanya-penerimaan ikut masuk sheet RM", sheet)
				}
			}
		}
	}
}

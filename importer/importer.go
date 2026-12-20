// Package importer membaca laporan "Detail Item Transaksi PKM" (.xlsx) dan
// mengubahnya menjadi model siap tampil/export: grup item (fill-down) + baris
// transaksi, tanpa baris Total dan tanpa header laporan.
package importer

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// Header kolom laporan (16 kolom), urutan persis seperti file sumber.
var Columns = []string{
	"Item Code", "Item Name", "Sub Io", "Location", "Lot Number", "Uom",
	"Beg. Balance", "Gross Qty Received", "Qty Received", "Qty Issuing",
	"Transaction Date", "Transaction Number", "End Balance",
	"Vendor / Reference", "Ref OU", "Ref IO",
}

// constColumns = indeks kolom A–F yang di-fill-down dari header grup item.
var constColumns = []int{0, 1, 2, 3, 4, 5}

// Transaksi satu baris data (sudah fill-down: kolom item terisi).
type Trans struct {
	RefIO  string   `json:"refIO"`  // kolom 16, untuk sort dalam grup
	Cells  []string `json:"cells"`  // 16 kolom, semua string (kosong = "")
	QtyOut float64  `json:"qtyOut"` // Qty Issuing (kolom 9) untuk ringkasan
	QtyIn  float64  `json:"qtyIn"`  // Qty Received (kolom 8) untuk ringkasan
}

// Item satu grup (satu header item + semua transaksinya).
type Item struct {
	Code     string
	Name     string
	SubIo    string
	Location string
	Lot      string
	Uom      string
	BegBal   string // nilai awal dari header grup (kolom G)
	EndBal   string // nilai akhir dari baris Total (kolom M)
	Trans    []Trans
}

// Key identitas unik item (code|subio|lot) untuk pencocokan centang export.
func (it Item) Key() string {
	return it.Code + "\x1f" + it.SubIo + "\x1f" + it.Lot
}

// QtyOutTotal total Qty Issuing grup.
func (it Item) QtyOutTotal() float64 {
	var s float64
	for _, t := range it.Trans {
		s += t.QtyOut
	}
	return s
}

// QtyInTotal total Qty Received grup.
func (it Item) QtyInTotal() float64 {
	var s float64
	for _, t := range it.Trans {
		s += t.QtyIn
	}
	return s
}

// Report hasil import satu file. Urutan Items = urutan asli file.
type Report struct {
	Source   string
	Sheet    string
	Items    []*Item
	NumItems int        // item unik (kode beda), untuk verifikasi
	Preamble [][]string // 18 baris pertama (judul + filter), 16 kolom per baris
}

// FindItem cari item by Key.
func (r *Report) FindItem(key string) *Item {
	for _, it := range r.Items {
		if it.Key() == key {
			return it
		}
	}
	return nil
}

// LoadFile membaca file .xlsx dari path.
func LoadFile(path string) (*Report, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("gagal membuka %s: %w", path, err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("file tidak punya sheet")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, fmt.Errorf("gagal membaca sheet %s: %w", sheets[0], err)
	}
	r := parse(rows)
	r.Source = filepath.Base(path)
	r.Sheet = sheets[0]
	return r, nil
}

// LoadReader membaca file .xlsx dari stream (upload).
func LoadReader(name string, rd io.Reader) (*Report, error) {
	f, err := excelize.OpenReader(rd)
	if err != nil {
		return nil, fmt.Errorf("gagal membuka %s: %w", name, err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("file tidak punya sheet")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, fmt.Errorf("gagal membaca sheet %s: %w", sheets[0], err)
	}
	r := parse(rows)
	r.Source = name
	r.Sheet = sheets[0]
	return r, nil
}

// parse memilah baris: header laporan (1–18) dibuang, baris 19 = header kolom
// (dibuang), lalu tiap grup = baris header item (kolom A terisi) diikuti baris
// transaksi (kolom A kosong), diakhiri baris Total (kolom G == "Total", dibuang).
func parse(rows [][]string) *Report {
	rep := &Report{}
	var cur *Item
	seenCode := map[string]bool{}
	for i, row := range rows {
		if i < 18 {
			// 18 baris pertama = judul + blok Filter/Parameter → simpan mentah.
			rep.Preamble = append(rep.Preamble, padRow(row))
			continue
		}
		if i == 18 {
			continue // baris 19 = header kolom (dibuang)
		}
		if isTotalRow(row) {
			if cur != nil {
				cur.EndBal = row[12]
			}
			cur = nil
			continue
		}
		code := norm(row[0])
		if code != "" {
			// Baris header grup item baru.
			cur = &Item{
				Code:     row[0],
				Name:     row[1],
				SubIo:    row[2],
				Location: row[3],
				Lot:      row[4],
				Uom:      row[5],
				BegBal:   row[6],
			}
			rep.Items = append(rep.Items, cur)
			if !seenCode[code] {
				seenCode[code] = true
				rep.NumItems++
			}
			continue
		}
		// Baris transaksi (kolom A–F kosong) → fill-down dari header grup.
		if cur == nil {
			continue
		}
		t := Trans{Cells: make([]string, len(Columns))}
		for c := 0; c < len(Columns); c++ {
			if c < len(row) {
				t.Cells[c] = row[c]
			}
		}
		for _, c := range constColumns {
			t.Cells[c] = cur.headerAt(c)
		}
		t.RefIO = t.Cells[15]
		t.QtyOut = ParseNum(t.Cells[9])
		t.QtyIn = ParseNum(t.Cells[8])
		cur.Trans = append(cur.Trans, t)
	}
	return rep
}

// headerAt nilai kolom header grup (A–F).
func (it *Item) headerAt(c int) string {
	switch c {
	case 0:
		return it.Code
	case 1:
		return it.Name
	case 2:
		return it.SubIo
	case 3:
		return it.Location
	case 4:
		return it.Lot
	case 5:
		return it.Uom
	}
	return ""
}

func isTotalRow(row []string) bool {
	g := ""
	if len(row) > 6 {
		g = row[6]
	}
	return strings.EqualFold(strings.TrimSpace(g), "Total")
}

// norm "" / spasi-only / zero-width jadi "".
func norm(s string) string {
	s = strings.TrimSpace(s)
	if s == "\u200e" || s == "\u200f" {
		return ""
	}
	return s
}

// padRow melengkapi baris agar selalu punya 16 kolom (kolom kurang = "").
func padRow(row []string) []string {
	out := make([]string, len(Columns))
	copy(out, row)
	return out
}

// ParseNum mengubah sel angka: number biasa ATAU string ber-koma ribuan
// ("2,754,783.587662"). Gagal / kosong = 0.
func ParseNum(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v
	}
	clean := strings.ReplaceAll(s, ",", "")
	if v, err := strconv.ParseFloat(clean, 64); err == nil {
		return v
	}
	// Buang karakter non-numerik sisa (mis. spasi tak putus).
	var b strings.Builder
	for _, r := range clean {
		if (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	v, _ := strconv.ParseFloat(b.String(), 64)
	return v
}

// TransactionDateKey mengubah sel Transaction Date (kolom 10) menjadi tanggal
// YYYY-MM-DD untuk pengelompokan harian. Format yang dikenali: "2026-11-02",
// serial number Excel ("46085" / "46085.5"), "02-11-2026", "2-November-2026",
// "02/11/2026". Kosong / tak terbaca = "" (dikelompokkan terpisah di export).
func TransactionDateKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "\u200e" || s == "\u200f" {
		return ""
	}
	// Bulan bernama (Indonesian / English, 3 huruf+).
	if d, ok := parseNamedMonth(s); ok {
		return d.Format("2006-01-02")
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		// Serial number Excel: hari sejak 1899-12-30.
		if v > 20000 && v < 80000 {
			days := int(v)
			return baseDate.AddDate(0, 0, days).Format("2006-01-02")
		}
		return ""
	}
	// Pisahkan tanggal saja (buang komponen jam).
	if i := strings.IndexAny(s, " T"); i > 0 {
		s = s[:i]
	}
	for _, d := range []string{"2006-01-02", "2006/01/02", "02-01-2006", "02/01/2006"} {
		if t, err := time.Parse(d, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// ExcelSerial mengubah "YYYY-MM-DD" (atau format tanggal lain yang dikenali
// TransactionDateKey) menjadi serial number Excel (hari sejak 1899-12-30),
// supaya sel header boleh bertipe DATE, bukan teks.
func ExcelSerial(s string) (int, bool) {
	key := TransactionDateKey(s)
	if key == "" {
		return 0, false
	}
	t, err := time.Parse("2006-01-02", key)
	if err != nil {
		return 0, false
	}
	return int(t.Sub(baseDate).Hours() / 24), true
}

// baseDate dasar serial number Excel.
var baseDate = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// monthNames daftar nama bulan (Indonesia + Inggris) → nomor bulan.
var monthNames = map[string]int{
	"jan": 1, "januari": 1, "january": 1,
	"feb": 2, "februari": 2, "february": 2,
	"mar": 3, "maret": 3, "march": 3,
	"apr": 4, "april": 4,
	"mei": 5, "may": 5,
	"jun": 6, "juni": 6, "june": 6,
	"jul": 7, "juli": 7, "july": 7,
	"agu": 8, "agt": 8, "aug": 8, "agustus": 8, "august": 8,
	"sep": 9, "sept": 9, "september": 9,
	"okt": 10, "oct": 10, "oktober": 10, "october": 10,
	"nov": 11, "nop": 11, "november": 11, "nopember": 11,
	"des": 12, "dec": 12, "desember": 12, "december": 12,
}

// parseNamedMonth mengenali tanggal ber-nama bulan: "2-November-2026",
// "2 November 2026", "Nov 2, 2026".
func parseNamedMonth(s string) (time.Time, bool) {
	f := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '/' || r == ' ' || r == ','
	})
	if len(f) != 3 {
		return time.Time{}, false
	}
	day, mon, year := 0, 0, 0
	for _, p := range f {
		if n, err := strconv.Atoi(p); err == nil {
			if n > 1900 {
				year = n
			} else if day == 0 {
				day = n
			}
			continue
		}
		if m, ok := monthNames[strings.ToLower(p)]; ok {
			mon = m
		}
	}
	if day == 0 || mon == 0 || year == 0 {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(mon), day, 0, 0, 0, 0, time.UTC), true
}

// FormatNum memformat float jadi string angka standar (tanpa pemisah ribuan)
// untuk ditulis ke sel export sbg number.
func FormatNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

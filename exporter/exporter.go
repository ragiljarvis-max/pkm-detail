// Package exporter menulis .xlsx rapi berisi hanya item tercentang, sudah
// di-transformasi: fill-down penuh (kolom A–F), Ref IO terurut abjad dalam
// tiap grup, urutan item = urutan asli file. Bentuk v0.4.0: 1 item = 1 blok
// table terpisah (header item merge A:F bold+fill abu, header transaksi 14
// kolom = urutan IMPORT tanpa Beg/End Balance, baris Saldo Awal tepat di bawah
// header, baris transaksi ter-group, baris Saldo Akhir), semua cell diberi
// border tipis. Tiap blok transaksi jadi Excel Table (ListObject) dgn filter
// sendiri. Transaksi ADZPH / BPBPH dapat dibuang sesuai opsi export.
package exporter

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ragiljarvis-max/pkm-detail/importer"
	"github.com/xuri/excelize/v2"
)

// argbBlack = warna hitam. excelize otomatis menambah prefix alpha "FF" pada
// string warna, jadi cukup "000000" (akan jadi FF000000). Jangan pakai 8-digit
// karena jadi 9 digit invalid (ditolak parser ketat seperti openpyxl).
const argbBlack = "000000"

// argbGray = warna abu-abu untuk teks petunjuk collapse. Sama seperti
// argbBlack, excelize otomatis menambah prefix alpha "FF" (jadi FF808080).
const argbGray = "808080"

// hintText = teks petunjuk cara memakai tombol +/− grouping (1x per sheet,
// persis di bawah 18 baris preamble, sebelum blok item pertama).
const hintText = "Petunjuk: klik tombol + / − di margin kiri untuk membuka/menutup detail tiap item."

// txCols = mapping kolom export → indeks di array 16 sel Trans.Cells.
// URUTAN PERSIS seperti importer.Columns (urutan IMPORT), TAPI TANPA
// "Beg. Balance" (idx 6) dan "End Balance" (idx 12). Hasilnya 14 kolom.
// Label header tiap kolom diambil dari importer.Columns[idx].
var txCols = []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 10, 11, 13, 14, 15}

// txNumeric = posisi (0-based dlm 14 kolom export) yang ditulis sbg number:
// Gross Qty Received, Qty Received, Qty Issuing.
var txNumeric = map[int]bool{6: true, 7: true, 8: true}

// blockCols = lebar blok (A..N).
const blockCols = 14

// Options = opsi export dari UI. Nil yang dikirim server sudah berisi default
// (ADZPH buang, BPBPH buang, item tanpa mutasi in/out dilewati, hanya item
// ber-"RMB." yang diexport, grouping tidak di-collapse).
type Options struct {
	ExcludeADZPH   bool // buang transaksi ber-ADZPH
	ExcludeBPBPH   bool // buang transaksi ber-BPBPH
	SkipNoTx       bool // lewati item tanpa transaksi in/out (Qty Received & Issuing = 0)
	OnlyRMB        bool // hanya item yang Item Code-nya mengandung "RMB."
	CollapseGroups bool // grouping outline langsung ter-collapse (baris detail hidden)
	// SplitRM: selain sheet Global, buat sheet "RM 1" & "RM 2" yang hanya berisi
	// transaksi dengan Ref IO mengandung salah satu prefix di RM1 / RM2.
	SplitRM bool
	RM1     []string // prefix Ref IO untuk sheet "RM 1" (default PK1,PK2,PK3,PK8)
	RM2     []string // prefix Ref IO untuk sheet "RM 2" (default PK5,PK6,PK7)
}

// refInRM true bila refIO mengandung salah satu prefix (abaikan besar/kecil
// huruf). Prefix kosong diabaikan.
func refInRM(refIO string, prefixes []string) bool {
	u := strings.ToUpper(refIO)
	for _, p := range prefixes {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p != "" && strings.Contains(u, p) {
			return true
		}
	}
	return false
}

// txKept true bila satu transaksi lolos filter ADZPH/BPBPH dan filter RM
// (rmFilter kosong = tanpa filter RM).
func txKept(t importer.Trans, opts Options, rmFilter []string) bool {
	num := trimSpace(t.Cells[txNumCol])
	if opts.ExcludeADZPH && strings.Contains(num, "ADZPH") {
		return false
	}
	if opts.ExcludeBPBPH && strings.Contains(num, "BPBPH") {
		return false
	}
	if len(rmFilter) > 0 && !refInRM(trimSpace(t.RefIO), rmFilter) {
		return false
	}
	return true
}

// itemMatches true bila item lolos filter tingkat item DAN (bila rmFilter
// aktif) masih punya minimal satu transaksi yang lolos filter RM.
func itemMatches(it *importer.Item, opts Options, rmFilter []string) bool {
	if opts.OnlyRMB && !codeHasRMB(it.Code) {
		return false
	}
	if opts.SkipNoTx && !itemHasMovement(it) {
		return false
	}
	if len(rmFilter) == 0 {
		return true
	}
	for _, t := range it.Trans {
		if txKept(t, opts, rmFilter) {
			return true
		}
	}
	return false
}

// itemHasMovement true bila item punya minimal 1 transaksi dengan qty in/out
// tidak nol. Item tanpa mutasi = tidak masuk/keluar.
func itemHasMovement(it *importer.Item) bool {
	for _, t := range it.Trans {
		if t.QtyIn != 0 || t.QtyOut != 0 {
			return true
		}
	}
	return false
}

// codeHasRMB true bila Item Code mengandung "RMB." (abaikan besar/kecil huruf).
func codeHasRMB(code string) bool {
	return strings.Contains(strings.ToUpper(code), "RMB.")
}

// colLetter mengubah indeks 0-based → huruf kolom (0=A, 9=J, dst).
func colLetter(i int) string {
	if i < 26 {
		return string(rune('A' + i))
	}
	return string(rune('A'+i/26-1)) + string(rune('A'+i%26))
}

// styles = kumpulan style excelize yang dibuat SEKALI per workbook lalu
// dipakai ulang di semua sheet (style id berlaku seluruh file).
type styles struct {
	border, header, itemHeader, title, hint int
}

// Build membuat workbook dari report (untuk preamble judul + filter) dan
// daftar item terpilih (pointer ke item report, jadi urutan asli file terjaga
// bila pemanggil iterasi sesuai urutan report). opts mengatur penyaringan
// transaksi/item dan collapse grouping (lihat Options). Bila opts.SplitRM
// aktif, workbook berisi 3 sheet: Global, RM 1, RM 2.
func Build(rep *importer.Report, items []*importer.Item, opts Options) (*excelize.File, int, error) {
	f := excelize.NewFile()

	// --- style dibuat SEKALI, dipakai ulang di semua sheet (jangan per-cell) ---
	// Style border tipis = indeks 1 pada excelize styleBorders ("thin").
	thin := []excelize.Border{
		{Type: "left", Style: 1, Color: argbBlack},
		{Type: "right", Style: 1, Color: argbBlack},
		{Type: "top", Style: 1, Color: argbBlack},
		{Type: "bottom", Style: 1, Color: argbBlack},
	}
	st := styles{}
	var err error
	if st.border, err = f.NewStyle(&excelize.Style{Border: thin}); err != nil {
		return nil, 0, err
	}
	if st.header, err = f.NewStyle(&excelize.Style{
		Border:    thin,
		Font:      &excelize.Font{Bold: true, Color: argbBlack},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"D9D9D9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	}); err != nil {
		return nil, 0, err
	}
	if st.itemHeader, err = f.NewStyle(&excelize.Style{
		Border: thin,
		Font:   &excelize.Font{Bold: true, Color: argbBlack},
		Fill:   excelize.Fill{Type: "pattern", Color: []string{"D9D9D9"}, Pattern: 1},
	}); err != nil {
		return nil, 0, err
	}
	// Judul laporan: bold tanpa border/fill.
	if st.title, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: argbBlack},
	}); err != nil {
		return nil, 0, err
	}
	// hintStyle: teks petunjuk collapse — italic + abu-abu, TANPA border
	// (bukan bagian table). Dibuat SEKALI, dipakai ulang.
	if st.hint, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Italic: true, Color: argbGray},
	}); err != nil {
		return nil, 0, err
	}

	// Nama Excel Table harus unik SE-LINTAS sheet → satu counter bersama.
	blockSeq := 0
	firstSheet := "Sheet1"
	count, err := writeSheet(f, firstSheet, rep, items, opts, nil, st, &blockSeq)
	if err != nil {
		return nil, 0, err
	}
	if opts.SplitRM {
		if err := f.SetSheetName(firstSheet, "Global"); err != nil {
			return nil, 0, err
		}
		sheets := []struct {
			name string
			rm   []string
		}{
			{"RM 1", opts.RM1},
			{"RM 2", opts.RM2},
		}
		for _, s := range sheets {
			if _, err := f.NewSheet(s.name); err != nil {
				return nil, 0, err
			}
			if _, err := writeSheet(f, s.name, rep, items, opts, s.rm, st, &blockSeq); err != nil {
				return nil, 0, err
			}
		}
	}
	return f, count, nil
}

// writeSheet menulis satu sheet lengkap (preamble + petunjuk + blok item).
// rmFilter kosong = semua transaksi (sheet Global); selain itu hanya item &
// transaksi yang Ref IO-nya mengandung salah satu prefix rmFilter.
func writeSheet(f *excelize.File, sheet string, rep *importer.Report, items []*importer.Item,
	opts Options, rmFilter []string, st styles, blockSeq *int) (int, error) {

	row := 1
	// --- PREAMBLE: judul + blok Filter/Parameter (1x, di paling atas) ---
	if rep != nil {
		for _, prow := range rep.Preamble {
			if err := writePreambleRow(f, sheet, row, prow, st.title); err != nil {
				return 0, err
			}
			row++
		}
	}
	// Tulis 1 baris petunjuk collapse (merge A:N, italic+abu, tanpa border) —
	// HANYA 1x per sheet, persis di bawah 18 baris preamble. Lalu 1 baris
	// kosong sebelum blok item pertama (total offset +2 baris).
	hintRow := row
	if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", hintRow), hintText); err != nil {
		return 0, err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", hintRow), fmt.Sprintf("N%d", hintRow)); err != nil {
		return 0, err
	}
	if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", hintRow), fmt.Sprintf("A%d", hintRow), st.hint); err != nil {
		return 0, err
	}
	row++ // baris petunjuk
	row++ // 1 baris kosong pemisah antara petunjuk dan blok item pertama

	count := 0
	for _, it := range items {
		if it == nil {
			continue
		}
		// Filter tingkat item (RMB. / tanpa mutasi) + filter RM bila aktif.
		if !itemMatches(it, opts, rmFilter) {
			continue
		}
		if count > 0 {
			row++ // 1 baris kosong pemisah antar item
		}
		n, err := writeBlock(f, sheet, row, *blockSeq, it, opts, rmFilter,
			st.border, st.header, st.itemHeader)
		if err != nil {
			return 0, err
		}
		*blockSeq = *blockSeq + 1
		row += n
		count++
	}
	// Properti sheet dipasang SETELAH semua blok (AutoFilter lama dahulu
	// menimpa sheetPr; kini tiap blok memakai Excel Table, tapi tetap dipasang
	// di akhir agar outlinePr summaryBelow pasti utuh utk grouping).
	if err := f.SetSheetProps(sheet, &excelize.SheetPropsOptions{
		OutlineSummaryBelow: boolPtr(true),
	}); err != nil {
		return 0, err
	}
	return count, nil
}

// writePreambleRow menulis satu baris preamble (16 kolom). Sel berisi
// "\u200e" (left-to-right mark) diperlakukan kosong. Merge judul A:P (baris
// dengan teks judul) atau C:P (baris filter), label di A + nilai di B.
func writePreambleRow(f *excelize.File, sheet string, row int, prow []string, titleStyle int) error {
	get := func(c int) string {
		if c < len(prow) {
			return cleanMark(prow[c])
		}
		return ""
	}
	a, b := get(0), get(1)
	if a != "" {
		if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", row), a); err != nil {
			return err
		}
	}
	if b != "" {
		if err := f.SetCellValue(sheet, fmt.Sprintf("B%d", row), b); err != nil {
			return err
		}
	}
	// Sisanya (C..P) ditulis apa adanya bila ada isinya (umumnya kosong).
	for c := 2; c < len(importer.Columns); c++ {
		if v := get(c); v != "" {
			if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), row), v); err != nil {
				return err
			}
		}
	}
	// Merge + bold judul.
	lastCol := colLetter(len(importer.Columns) - 1) // P
	if a == "Laporan Detail Item Transaksi" && b == "" {
		if err := f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", lastCol, row)); err != nil {
			return err
		}
		return f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("A%d", row), titleStyle)
	}
	if a != "" || b != "" {
		return f.MergeCell(sheet, fmt.Sprintf("C%d", row), fmt.Sprintf("%s%d", lastCol, row))
	}
	return nil
}

// cleanMark mengembalikan "" bila sel hanya berisi left-to-right/right-to-left
// mark, selain itu string aslinya TANPA memangkas spasi (label seperti
// "Periode awal" / "Sub Io" wajib mempertahankan spasi agar merge judul
// "Laporan Detail Item Transaksi" tetap cocok).
func cleanMark(s string) string {
	s = strings.Trim(s, "\u200e\u200f")
	if s == "" {
		return ""
	}
	return s
}

// boolPtr mengembalikan pointer ke bool (utk SheetPropsOptions).
func boolPtr(b bool) *bool { return &b }

// writeBlock menulis SATU blok table utk satu item mulai baris start,
// mengembalikan jumlah baris terpakai. blockIndex = indeks blok (utk nama
// Excel Table unik).
//
// Tata letak blok (v0.4.0, kolom = urutan IMPORT tanpa Beg/End Balance):
//
//	r+0   INFO ITEM   : A..F nilai (Code..Uom), merge A:F, bold+fill abu.
//	                     G..N kosong tapi tetap diberi border.
//	r+1   HEADER trx  : 14 label kolom (importer.Columns via txCols).
//	                     >>> baris pertama EXCEL TABLE.
//	r+2   SALDO AWAL  : A = "Saldo Awal" (merge A:F), H = ParseNum(BegBal).
//	                     >>> baris DATA PERTAMA, tepat di bawah header table.
//	r+3.. transaksi   : urut Ref IO, 14 kolom, outlineLevel = 1 (grouping).
//	terakhir SALDO AKHIR: A = label (merge A:F), H = ParseNum(EndBal)
//	                     (BUKAN total Qty Issuing); outlineLevel = 1.
//
// Tiap blok transaksi jadi Excel Table (ListObject) dgn dropdown filter
// sendiri; rentang table HANYA header + baris transaksi (tanpa baris saldo /
// info item). Grouping outline tetap utuh.
func writeBlock(f *excelize.File, sheet string, start, blockIndex int, it *importer.Item,
	opts Options, rmFilter []string, borderStyle, headerStyle, itemHeaderStyle int) (int, error) {

	// Sort Ref IO alfabetis DI DALAM grup (stabil: tie → urutan asli).
	trs := make([]importer.Trans, len(it.Trans))
	copy(trs, it.Trans)
	sort.SliceStable(trs, func(i, j int) bool {
		return trs[i].RefIO < trs[j].RefIO
	})

	r := start

	// --- baris r+0: INFO ITEM (nilai A..F), merge A:F ---
	info := []string{
		trimSpace(it.Code), trimSpace(it.Name), trimSpace(it.SubIo),
		trimSpace(it.Location), trimSpace(it.Lot), trimSpace(it.Uom),
	}
	for c, v := range info {
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), r), v); err != nil {
			return 0, err
		}
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("F%d", r)); err != nil {
		return 0, err
	}
	if err := applyStyleRow(f, sheet, r, itemHeaderStyle); err != nil {
		return 0, err
	}
	r++

	// --- baris r+1: HEADER transaksi (14 kolom, urutan IMPORT) ---
	headerRow := r
	for c, ci := range txCols {
		cell := fmt.Sprintf("%s%d", colLetter(c), r)
		if err := f.SetCellValue(sheet, cell, importer.Columns[ci]); err != nil {
			return 0, err
		}
		if err := f.SetCellStyle(sheet, cell, cell, headerStyle); err != nil {
			return 0, err
		}
	}
	r++

	// --- baris r+2: SALDO AWAL (label merge A:F, nilai di kolom H) ---
	if err := writeSaldoRow(f, sheet, r, "Saldo Awal", importer.ParseNum(it.BegBal),
		borderStyle, itemHeaderStyle); err != nil {
		return 0, err
	}
	r++

	// --- baris r+3+: transaksi item (urut Ref IO) — di-group outline level 1 ---
	lastTxRow := 0
	for _, t := range trs {
		if !txKept(t, opts, rmFilter) {
			continue
		}
		for c, ci := range txCols {
			cell := fmt.Sprintf("%s%d", colLetter(c), r)
			if txNumeric[c] {
				s := trimSpace(t.Cells[ci])
				if s == "" {
					if err := f.SetCellValue(sheet, cell, ""); err != nil {
						return 0, err
					}
				} else if err := f.SetCellValue(sheet, cell, importer.ParseNum(s)); err != nil {
					return 0, err
				}
			} else if err := f.SetCellValue(sheet, cell, trimSpace(t.Cells[ci])); err != nil {
				return 0, err
			}
			if err := f.SetCellStyle(sheet, cell, cell, borderStyle); err != nil {
				return 0, err
			}
		}
		// Baris transaksi masuk grup outline level 1 (bisa di-collapse/expand).
		if err := f.SetRowOutlineLevel(sheet, r, 1); err != nil {
			return 0, err
		}
		// Opsi grouping collapse: sembunyikan baris detail sejak awal. Excel
		// menampilkan grup sebagai ter-collapse (tombol + di margin).
		if opts.CollapseGroups {
			if err := f.SetRowVisible(sheet, r, false); err != nil {
				return 0, err
			}
		}
		lastTxRow = r
		r++
	}

	// --- Excel Table per blok: header + baris transaksi saja (A..N) ---
	if lastTxRow > 0 {
		if err := addBlockTable(f, sheet, blockIndex, it.Code, headerRow, lastTxRow); err != nil {
			return 0, err
		}
	}
	// Bila semua transaksi terbuang (sisa 0), blok tetap utuh: info item +
	// header table + Saldo Awal + Saldo Akhir tanpa baris transaksi, tanpa
	// table/filter (excelize menolak table 1 baris → hindari file korup).

	// --- baris terakhir blok: SALDO AKHIR (EndBal di kolom H) ---
	if err := writeSaldoRow(f, sheet, r, "Saldo Akhir", importer.ParseNum(it.EndBal),
		borderStyle, itemHeaderStyle); err != nil {
		return 0, err
	}
	// Baris Saldo Akhir juga bagian grup outline level 1 (ringkasan di bawah).
	if err := f.SetRowOutlineLevel(sheet, r, 1); err != nil {
		return 0, err
	}
	r++

	return r - start, nil
}

// txNumCol = indeks kolom Transaction Number di array 16 sel Trans.Cells
// (dipakai utk filter ADZPH / BPBPH).
const txNumCol = 11

// writeSaldoRow menulis satu baris saldo (Saldo Awal / Saldo Akhir) sebagai
// BARIS DATA biasa — TANPA merge, TANPA fill/bold (bukan bagian header):
// label di A, nilai di kolom H (Qty Received), semua cell hanya diberi border
// tipis seperti baris transaksi. Ini mencegah baris saldo tampak seperti
// lanjutan header dan menghindari merge yang membuat Excel anggap file korup.
func writeSaldoRow(f *excelize.File, sheet string, row int, label string, val float64,
	borderStyle, itemHeaderStyle int) error {
	_ = itemHeaderStyle // tidak dipakai: baris saldo polos, bukan header
	if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", row), label); err != nil {
		return err
	}
	// Sengaja TIDAK merge A:F — merge di baris tepat di bawah table range
	// membuat Excel menandai file bermasalah.
	if err := applyStyleRow(f, sheet, row, borderStyle); err != nil {
		return err
	}
	if err := f.SetCellValue(sheet, fmt.Sprintf("H%d", row), val); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, fmt.Sprintf("H%d", row), fmt.Sprintf("H%d", row), borderStyle)
}

// addBlockTable menjadikan rentang [headerRow..lastTxRow] × A..N sebuah Excel
// Table (ListObject) dgn dropdown filter independen per blok. Nama table unik
// dari indeks blok + Item Code tersanitasi; style netral (tanpa stripes) agar
// border kustom tetap tampil. Tidak menyentuh sheetPr → grouping outline utuh.
func addBlockTable(f *excelize.File, sheet string, blockIndex int, code string,
	headerRow, lastTxRow int) error {
	name := fmt.Sprintf("T%d_%s", blockIndex, sanitizeTableName(code))
	return f.AddTable(sheet, &excelize.Table{
		Name:              name,
		Range:             fmt.Sprintf("A%d:N%d", headerRow, lastTxRow),
		StyleName:         "",
		ShowRowStripes:    boolPtr(false),
		ShowColumnStripes: false,
		ShowFirstColumn:   false,
		ShowLastColumn:    false,
	})
}

// sanitizeTableName mengubah kode item jadi bagian nama Excel Table yang sah:
// hanya huruf/angka/underscore, sisanya diganti underscore (Excel melarang
// spasi & karakter aneh pada nama table).
func sanitizeTableName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		out = "item"
	}
	return out
}

// applyStyleRow memberi style pada seluruh kolom blok (A..N) satu baris.
func applyStyleRow(f *excelize.File, sheet string, row, style int) error {
	for c := 0; c < blockCols; c++ {
		cell := fmt.Sprintf("%s%d", colLetter(c), row)
		if err := f.SetCellStyle(sheet, cell, cell, style); err != nil {
			return err
		}
	}
	return nil
}

// WriteBytes serialisasi workbook ke byte (untuk diunduh / disimpan).
func WriteBytes(f *excelize.File) ([]byte, error) {
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Serve mengirim workbook sbg unduhan .xlsx. opts mengatur penyaringan
// transaksi/item dan collapse grouping (lihat Options).
func Serve(w http.ResponseWriter, rep *importer.Report, items []*importer.Item, baseName string,
	opts Options) error {
	f, rows, err := Build(rep, items, opts)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := WriteBytes(f)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%s_%s.xlsx", baseName, time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
	_ = rows
	return nil
}

// trimSpace memperlakukan spasi-only / zero-width sebagai kosong.
func trimSpace(s string) string {
	out := ""
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\u200e' || r == '\u200f' || r == '\u00a0' {
			continue
		}
		out += string(r)
	}
	return out
}

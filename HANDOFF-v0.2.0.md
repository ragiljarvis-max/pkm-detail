# HANDOFF — pkm-detail v0.2.0 (ubah bentuk export + collapse UI)

Project: `~/projects/pkm-detail` (Go single-binary ala zigma). Versi sekarang v0.1.1.
WAJIB version bump ke **v0.2.0** (update `version.go` AppVersion; build.sh ikut otomatis).
Jangan hapus folder `bin/V0.1.0/` atau `bin/V0.1.1/` — cukup buat `bin/V0.2.0/`.

## Konteks data (sudah diverifikasi — jangan diagnosa ulang)
- Import `excel/PKM-DETAIL.xlsx` → 250 item unik, 301 grup.
- Tiap `importer.Item` punya: `Code, Name, SubIo, Location, Lot, Uom, BegBal, EndBal, Trans`.
  - `BegBal` = SALDO AWAL grup (contoh `"2,754,783.587662"`, string ber-koma; parse via
    `importer.ParseNum`).
  - `EndBal` = SALDO AKHIR grup (contoh `"1,866,554.141663"`).
  - `Trans` = baris transaksi; tiap `Trans.Cells` 16 kolom (indeks 0..15), `Trans.RefIO` = kolom 15.
- Kolom (importer.Columns, 16): `Item Code, Item Name, Sub Io, Location, Lot Number, Uom,
  Beg. Balance, Gross Qty Received, Qty Received, Qty Issuing, Transaction Date,
  Transaction Number, End Balance, Vendor / Reference, Ref OU, Ref IO`.
- Saldo awal/akhir TIDAK ada di baris transaksi (kolom 6 & 12 kosong di Trans) — sumbernya
  field `Item.BegBal` / `Item.EndBal`.

## PERUBAHAN 1 — Export: 1 item = 1 table terpisah
File: `exporter/exporter.go`. BENTUK LAMA (satu sheet rata, 1 header di baris 1, semua item
nyambung) DIGANTI.

Bentuk BARU, tiap item menghasilkan SATU blok table, dipisah 1 baris kosong antar item,
urutan item = urutan asli file:

```
[baris 1]  ITEM HEADER — nilai (bukan label):
           A=Item Code, B=Item Name, C=Sub Io, D=Location, E=Lot Number, F=Uom,
           G="Saldo Awal", H=<nilai BegBal>,
           (i) kolom i="Saldo Akhir", j=i+1, nilai EndBal)
           → baris ini DIGABUNG (merge) A:F dan diberi style bold + fill abu muda.
[baris 2]  HEADER transaksi (10 kolom, mulai kolom A):
           Transaction Date | Transaction Number | Ref IO | Location | Lot Number | Uom |
           Qty Received | Qty Issuing | Beg. Balance | End Balance
           (pakai indeks Cells yang SAMA dengan renderTrans di app.js: [10,11,15,3,4,5,8,9,6,12])
[baris 3+] baris transaksi item itu, Ref IO sudah di-sort abjad stabil dalam grup.
[baris terakhir blok] SALDO AKHIR — baris ringkasan:
           merge A..F beri label "Saldo Akhir", kolom Qty Received = total QtyIn grup,
           kolom Qty Issuing = total QtyOut grup, kolom End Balance = nilai EndBal.
           (total QtyIn/QtyOut ada di Item.QtyInTotal()/QtyOutTotal(), atau jumlahkan sendiri.)
[1 baris kosong] pemisah antar item.
```

### WAJIB: semua cell digaris (border)
- SEMUA cell di setiap blok table (item header, header transaksi, semua baris transaksi,
  baris saldo akhir) WAJIB diberi border tipis semua sisi (top/bottom/left/right) memakai
  `excelize.NewStyle` + `Style.Border` (Type="thin"). Terapkan via `f.SetCellStyle`.
- Buat style sekali (mis. `borderStyle`, `headerStyle`, `itemHeaderStyle`) lalu pakai ulang,
  JANGAN bikin style baru per cell (bikin file bengkak).

### Lainnya
- Hapus freeze baris-1 + autofilter global lama (tak relevan lagi karena multi-table).
- Boleh tetap 1 sheet. Nama sheet bebas (mis. "Rekap").
- Angka tetap ditulis sebagai number (pakai `setCell`/`isNumericCol` yang sudah ada).
- `Serve()` signature & endpoint `/api/v1/export` TIDAK berubah.

## PERUBAHAN 2 — UI: tombol collapse/hide per table
File: `web/js/app.js` (+ `web/css/app.css` bila perlu).
- Sekarang tiap grup sudah punya expand (`.col-exp`). TAMBAH kemampuan collapse/hide yang
  menyembunyikan SELURUH blok table item (bukan cuma menandai class).
- Tombol collapse di samping header table: klik → sembunyikan baris transaksi item itu
  (table detail), tinggal baris header item. Klik lagi → muncul lagi (toggle).
- Ikon/label jelas (mis. `▾` saat terbuka, `▸` saat tertutup), ada di kolom aksi.
- State collapse disimpan di `state.collapsed` (Set of key), toggle per item.
- Pastikan collapse TIDAK mengubah apa pun yang dikirim ke export (`state.selected` tetap
  sumber kebenaran item terpilih).

## PERUBAHAN 3 — Export: pertahankan 18 baris header laporan di paling atas (1x per sheet)
18 baris pertama file sumber (judul + blok Filter/Parameter) JANGAN dibuang. Tulis PERSIS
sekali di paling atas sheet, sebelum blok item pertama.

Isi asli (sheet `before`, baris 1–18; banyak sel berisi `"\u200e"` = left-to-right mark,
perlakukan sebagai kosong saat menulis):
```
R2  A: "Laporan Detail Item Transaksi"            (merge A:P)
R4  A: "Filter / Parameter"                        (merge A:B), C:P kosong
R6  A: "Responsibility/IO"   B: "PKM"             (merge C:P)
R7  A: "Sub Io"                                   (merge C:P)
R8  A: "Location / Cell"                          (merge C:P)
R9  A: "Item Code"                                (merge C:P)
R10 A: "Periode awal"      B: "1-November-2026"   (merge C:P)
R11 A: "Periode akhir"     B: "30-November-2026"  (merge C:P)
R12 A: "Report Type"       B: "All Detail"        (merge C:P)
R13 A: "Transaction Type"  B: "All"               (merge C:P)
R15 A: "Laporan Detail Item Transaksi"            (merge C:P)
R16 A: "PERIODE"           B: "1-November-2026 - 30-November-2026" (merge C:P)
R17 A: "WAREHOUSE"                                (merge C:P)
```
(Baris 1,3,5,14,18 praktis kosong — boleh ditulis kosong agar posisi baris = asli, atau
lewati; yang penting blok judul+filter utuh di atas.)

Implementasi:
- `importer`: tangkap 18 baris pertama saat `parse` (sekarang di-`continue` untuk `i<19`).
  Simpan ke field baru `Report.Preamble [][]string` (mentah 16 kolom per baris).
- `exporter.Build`: sebelum menulis blok item pertama, tulis `rep.Preamble` dari baris 1.
  Terapkan merge + bold utk judul agar mirip asli. KEMUDIAN blok item mulai setelahnya
  (dengan 1 baris kosong pemisah).
- Karena kini ada preamble di atas, jangan pakai `row=2` hardcoded — pakai kursor baris
  berjalan. Blok item pertama mulai setelah preamble + 1 baris kosong.
- `Serve()` signature kini butuh akses ke preamble → ubah `Serve(w, items, base)` menjadi
  `Serve(w, rep *importer.Report, items []*importer.Item, base)` ATAU tambah param preamble.
  Sesuaikan `server.go handleExport` (panggil dengan `rep`). Endpoint & respons TIDAK berubah.

## Verifikasi (lakukan semua, lalu laporkan buktinya)
1. `bash build.sh` sukses, guard statis lulus, `bin/V0.2.0/pkm-detail_V0.2.0_linux-amd64
   -version` cetak v0.2.0, `go vet ./...` bersih.
2. Export 2 item → buka file .xlsx hasil (pakai python + openpyxl di venv
   `/home/alfamart/.hermes/installs/10f8dce836cb4be2/environments/2b25ff19d5a847d78500dc3c801ff0dd/venv/bin/python3`)
   dan CETAK bukti:
   - tiap item = blok terpisah, ada header item + header transaksi sendiri;
   - baris Saldo Awal (nilai BegBal) & baris Saldo Akhir (nilai EndBal + total QtyIn/QtyOut) ADA;
   - border tipis terpasang (cek `cell.border.left.style == 'thin'` dll pada sampel cell);
   - Ref IO terurut abjad dalam tiap blok; urutan item = urutan asli.
3. UI: jalankan server (`--no-window`), drive via Chrome headless + CDP
   (chromium: `$HOME/.cache/ms-playwright/chromium-1194/chrome-linux/chrome`,
   lib: `LD_LIBRARY_PATH=$HOME/.local/playwright-libs/usr/lib/x86_64-linux-gnu`,
   flag `--headless=new --remote-debugging-port=9334 --no-sandbox --user-data-dir=/tmp/pkm-v2`).
   Import → klik tombol collapse → buktikan table detail jadi tersembunyi (count baris
   berkurang), klik lagi → muncul. Laporkan hasil.

## Laporan akhir
File diubah, versi baru, hasil build, bukti export (struktur blok + border + baris saldo),
dan bukti tombol collapse UI jalan.

# pkm-detail

Go single-binary (ala zigma) untuk import laporan Excel ERP **"Laporan Detail Item
Transaksi PKM"**, pilih item, lalu export .xlsx bersih per item.

## Fitur
- Import Excel ERP (250 item / 301 grup), fill-down identitas item.
- **Opsi kolom `Receiving` (BPBPH)** dan **kolom `Return` (ADZPH)** di dropdown
  ⚙: saat dicentang, baris transaksi penerimaan ikut diexport dan kolomnya
  muncul di semua sheet (Qty Received baris BPBPH / ADZPH, dipasang sesudah
  Qty Issuing). Di sheet RM 1 / RM 2 baris penerimaan bersifat netral RM
  sehingga kolomnya tetap terisi (default kedua opsi mati).
- Opsi **Show Formula**: angka penting ditulis sebagai rumus Excel
  (asal angka bisa ditelusuri) — saldo akhir, Receiving/Return, dan total.
- Format angka gaya Indonesia otomatis: `123.123.123,22` (2 desimal).
- Picker item: dropdown + checkbox, pilih mana yang diexport.
- Export **1 item = 1 table**: header table, Saldo Awal (baris pertama, di bawah
  header), transaksi, Saldo Akhir (baris terakhir). Kolom = urutan import tanpa
  kolom Beg./End. Balance.
- **Excel Table (ListObject) per blok** → AutoFilter independen per item.
- **Collapse/expand** native Excel (grouping outline, tombol `+`/`−` di margin) +
  baris petunjuk.
- Checkbox export (dropdown icon ⚙): kolom **Return (ADZPH)** & **Receiving
  (BPBPH)** (default keduanya mati), lewati item **tanpa transaksi in/out**
  (default aktif), hanya item **"RMB."** (default aktif), dan **grouping
  collapse** untuk report Excel (default nonaktif).
- **Split RM**: pecah export jadi 3 sheet — **Global** (semua, sama seperti
  sebelumnya), **RM 1** (Ref IO PK1/PK2/PK3/PK8), **RM 2** (Ref IO
  PK5/PK6/PK7). Prefix per sheet bisa diubah lewat checkbox di dropdown ⚙.
- Border tipis, urutan item & sort Ref IO abjad per item, 18 baris header laporan
  dipertahankan.

## Build
```bash
bash build.sh          # linux statis + windows portable, guard glibc, checksum
./bin/V0.12.0/pkm-detail_V0.12.0_linux-amd64 --version
```
Artefak di `bin/V<versi>/` (tidak di-commit; diunggah sebagai Release assets).

## Jalankan
```bash
./bin/V0.6.0/pkm-detail_V0.6.0_linux-amd64            # buka jendela native (Chrome --app)
./bin/V0.6.0/pkm-detail_V0.6.0_linux-amd64 --no-window --port 40219
```
Auto reuse port + auto kill proses yang memakai port yang sama.

## Struktur
`main.go` `server.go` `ui.go` `helpers.go` `paths.go` `portinfo.go` `portowner_*`
`proc_*` `window_windows.go` `assets.go` + `importer/` `exporter/` `web/`
`excel/` (contoh laporan) `build.sh` `version.go`.

## Versi
Lihat `version.go` (`AppVersion`) & CHANGELOG di bawah.

### 0.13.0
- Opsi export diganti jadi berorientasi kolom: **`Kolom Receiving (BPBPH)`** &
  **`Kolom Return (ADZPH)`** (default mati). Tercentang = baris penerimaan
  diikutkan + kolomnya muncul; perilaku sama seperti versi sebelumnya, hanya
  labelnya sekarang sesuai maksud (bukan "buang transaksi").
- Sheet **RM 1 / RM 2**: baris penerimaan BPBPH / ADZPH kini **netral RM** —
  tidak difilter Ref IO, jadi kolom `Receiving` / `Return` benar-benar terisi
  di semua sheet per item (sebelumnya kosong karena BPBPH/ADZPH tidak punya
  Ref IO). Item tetap hanya masuk sheet RM bila punya transaksi issuing RM
  tersebut; penerimaan tidak membuat item pindah/masuk RM.
- Test baru: `TestRMReceiptRowsNeutral`.

### 0.12.0
- **Kolom `Return`** di semua sheet saat transaksi **ADZPH tidak dibuang** —
  perilakunya persis seperti `Receiving` untuk BPBPH (Qty Received baris ADZPH).
  Urutan kolom transaksi: `Qty Issuing | Receiving | Return`, lalu sisanya.
  Lebar blok: 14 dasar, 15 bila satu kolom inflow aktif, 16 bila keduanya.
  - `Rekap Harian` ×3: per tanggal dapat `Receiving` dan/atau `Return` +
    kolom `Total Receiving` / `Total Return`; tabel total per item dapat
    `Return`, `Hari return`, `Rata² return/hari`.
  - `Rangkuman` ×3: kolom `Return`, `Hari Return`, `Rata² Return/Hari`.
- **Opsi `Show Formula`** (dropdown ⚙): sel angka penting ditulis sebagai RUMUS
  Excel supaya asal angkanya bisa ditelusuri.
  - `Saldo Akhir` = `=SaldoAwal + SUM(Qty Received) - SUM(Qty Issuing)`
    (Receiving/Return tidak dijumlah lagi — sudah termasuk di Qty Received).
  - `Receiving` / `Return` per baris = `=<kolom Qty Received baris itu>`.
  - `Total RM`, `Total Receiving`, `Total Return` di baris TOTAL per hari =
    `=SUM(kolom di atasnya)`; total per item di crosstab = jumlah sel hariannya.
- **Format angka gaya Indonesia** untuk semua sheet: pemisah ribuan titik,
  desimal koma, **tepat 2 angka desimal** (`123.123.123,22`). Kode format
  ditulis kanonik `[$-421]#,##0.00` agar Excel selalu menampilkannya demikian
  walau locale-nya bukan Indonesia. Jumlah hari aktif pakai `[$-421]#,##0`.
- Test baru: `TestReturnToggle`, `TestBlockWidthMatrix`, `TestShowFormula`,
  `TestNumFmtIndonesian`.

### 0.11.0
- **Kolom `Receiving`** di semua sheet saat transaksi **BPBPH tidak dibuang**
  (checkbox "Buang transaksi BPBPH" dimatikan). Kolom ini berisi `Qty Received`
  baris penerimaan BPBPH saja; baris transaksi lain dibiarkan kosong.
  - Sheet `Global` / `RM 1` / `RM 2`: kolom ke-15, disisipkan tepat sesudah
    `Qty Issuing` (J) sehingga keluar/masuk berpasangan. Excel Table per blok
    ikut melebar ke `A..O`.
  - `Rekap Harian` (3 sheet): crosstab per tanggal jadi `RM 1 | RM 2 | Receiving`
    + kolom `Total Receiving`; tabel Total per item dapat `Receiving`,
    `Hari receiving`, `Rata² receiving/hari`.
  - `Rangkuman` (3 sheet): kolom `Receiving`, `Hari Receiving`,
    `Rata² Receiving/Hari`.
  - Saat BPBPH dibuang (default) layout lama 14 kolom tetap persis sama.
- Receiving **tidak** diatribusikan ke RM (BPBPH tidak punya Ref IO) dan
  **tidak** ikut dihitung sebagai issuing.
- Nilainya diambil dari `Qty Received`, fallback ke `Gross Qty Received` bila
  kolom Qty Received kosong.
- Test baru: `TestReceivingToggle` (agregasi) & `TestReceivingColumn` (layout
  semua 9 sheet, kedua mode).

### 0.10.0
- Rekap Harian dipecah jadi **3 sheet**: `Rekap Harian RM1 & RM2`,
  `Rekap Harian RM1`, `Rekap Harian RM2` (bukan lagi 3 blok berdampingan).
- Rangkuman juga **3 sheet**: `Rangkuman RM1 & RM2`, `Rangkuman RM1`,
  `Rangkuman RM2`.
- Kolom item (A–C: Item Code, Item Name, Uom) **di-freeze** di keenam sheet rekap
  (+ baris judul) supaya identitas item tetap terlihat saat scroll ke kanan.
- **Autofit** juga dipasang di sheet `Global`, `RM 1`, `RM 2` (baris petunjuk
  dilewati agar kolom Item Code tidak selebar kalimat).
- Excel Table per sheet rekap: `TblRekap_Harian_RM1___RM2`, dst (nama unik).

### 0.9.0
- Rekap Harian: tiga blok berdampingan — **(RM 1 & RM 2)**, **(RM 1)**, **(RM 2)** —
  masing-masing crosstab item × tanggal + Total RM, TOTAL per hari, dan tabel
  Total per item (issuing, hari aktif, rata²/hari).
- Rangkuman: tiga blok sama — **(RM 1 + RM 2)**, **(RM 1)**, **(RM 2)** — Saldo
  Awal, issuing, hari aktif, rata²/hari per RM, plus baris TOTAL.
- **Autofit semua kolom** kedua sheet: lebar mengikuti isi terpanjang sehingga
  angka tidak lagi tampil `#####` dan tidak perlu resize manual.
- Freeze pane di Rekap Harian & Rangkuman **dihapus** (header tetap baris 1–2
  saja, tanpa pembekuan).
- Fix `colLetter` (A…Z, AA…ZZ, AAA…): sebelumnya salah untuk kolom ≥ AA sehingga
  header blok ke-2/3 tertulis di alamat keliru → Excel menamai kolomnya
  `ColumnN`. Kini 0 nama kolom otomatis.

### 0.8.2
- Rekap Harian: header jadi **satu baris** — setiap kolom berlabel
  `2026-11-02 RM 1` / `2026-11-02 RM 2`, jadi tidak ada lagi nama otomatis
  `Column5 / Column7 / …` (excelize hanya memakai sel header pertama & menolak
  nilai date sebagai nama kolom).
- Kolom `Total` dipecah jadi `Total RM 1` & `Total RM 2` di ujung kanan.
- Freeze pane kedua sheet rekap: hanya 1 baris header (Rekap) / 1 baris header
  (Rangkuman), sama seperti sheet RM 1 / RM 2.

### 0.8.1
- Fix Rekap Harian: header kolom tanggal dulu kosong sehingga Excel menamainya
  `Column5 / Column7 / …`; sekarang setiap sel header berisi nilai (tanggal
  sebagai sel **date** asli + `RM 1`/`RM 2`).
- Sheet Rekap Harian & Rangkuman **tanpa** preamble laporan (judul laporan …
  WAREHOUSE) — cukup baris 1 judul rekap, lalu header tabel + isi.
- Freeze pane di kedua sheet rekap kini **hanya baris header**, sama seperti
  sheet RM 1 / RM 2 (sebelumnya ikut membekukan kolom).

### 0.8.0
- Sheet baru **Rekap Harian**: crosstab item × tanggal pengeluaran, dua kolom
  (RM 1 / RM 2) per tanggal, kolom Total, TOTAL per hari, dan tabel Total per
  item (issuing, hari aktif, rata²/hari).
- Sheet baru **Rangkuman**: Saldo Awal per item + issuing, hari aktif, dan
  rata² issuing per hari untuk RM 1 & RM 2.
- Pengeluaran = `Qty Issuing > 0`; tanggal dari Transaction Date (dikenali
  semua format: `YYYY-MM-DD`, serial Excel, `DD-MM-YYYY`, `2-November-2026`);
  RM ditentukan dari Ref IO transaksi (RM 1: PK1/2/3/8, RM 2: PK5/6/7).
- Opsi baru di dropdown ⚙: **Buang item code** — default membuang
  `RMB.WATERGLS.BE50/51`, `RMB.BODY0000.AFALPUTIH`, `RMB.BODY0000.PECAHSFDF`
  dari semua sheet.

### 0.7.0
- Opsi baru **Split RM**: export jadi 3 sheet — Global (semua, sama seperti
  sebelumnya), RM 1 dan RM 2 yang memfilter kolom Ref IO.
- Prefix Ref IO per sheet RM bisa diatur lewat checkbox (default RM 1:
  PK1/PK2/PK3/PK8; RM 2: PK5/PK6/PK7).
- Item yang tidak punya transaksi cocok tidak ikut ditulis di sheet RM.

### 0.6.0
- Opsi export dipindah ke dropdown checkbox di balik icon gear (⚙).
- BPBPH sekarang default dibuang (sebelumnya default diikutkan).
- Opsi baru: lewati item tanpa transaksi in/out (default aktif), hanya item
  Item Code mengandung "RMB." (default aktif), grouping collapse untuk report
  Excel (default nonaktif).

### 0.5.1
- Fix: baris Saldo Awal & Saldo Akhir jadi baris data polos (tanpa merge/fill/bold)
  — sebelumnya kena style header + merge yang membuat Excel menandai file bermasalah.

### 0.5.0
- Tambah baris petunjuk collapse di export.

### 0.4.0
- Kolom export = urutan import (14 kolom, tanpa Beg/End Balance); saldo jadi baris;
  AutoFilter via Excel Table per blok; checkbox ADZPH + BPBPH.

### 0.3.0
- Saldo jadi baris + percobaan AutoFilter.

### 0.2.x
- 1 item = 1 table, border, baris saldo, grouping outline; fix spasi label & warna.

### 0.1.x
- Import + fill-down + picker + export .xlsx bersih; fix tag JSON frontend.

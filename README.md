# pkm-detail

Go single-binary (ala zigma) untuk import laporan Excel ERP **"Laporan Detail Item
Transaksi PKM"**, pilih item, lalu export .xlsx bersih per item.

## Fitur
- Import Excel ERP (250 item / 301 grup), fill-down identitas item.
- Picker item: dropdown + checkbox, pilih mana yang diexport.
- Export **1 item = 1 table**: header table, Saldo Awal (baris pertama, di bawah
  header), transaksi, Saldo Akhir (baris terakhir). Kolom = urutan import tanpa
  kolom Beg./End. Balance.
- **Excel Table (ListObject) per blok** → AutoFilter independen per item.
- **Collapse/expand** native Excel (grouping outline, tombol `+`/`−` di margin) +
  baris petunjuk.
- Checkbox export (dropdown icon ⚙): buang transaksi **ADZPH** & **BPBPH**
  (default keduanya buang), lewati item **tanpa transaksi in/out** (default aktif),
  hanya item **"RMB."** (default aktif), dan **grouping collapse** untuk report
  Excel (default nonaktif).
- Border tipis, urutan item & sort Ref IO abjad per item, 18 baris header laporan
  dipertahankan.

## Build
```bash
bash build.sh          # linux statis + windows portable, guard glibc, checksum
./bin/V0.6.0/pkm-detail_V0.6.0_linux-amd64 --version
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

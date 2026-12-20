package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ragiljarvis-max/pkm-detail/exporter"
	"github.com/ragiljarvis-max/pkm-detail/importer"
)

// reportStore menyimpan hasil import in-memory (single user, lokal).
type reportStore struct {
	mu sync.Mutex
	m  map[string]*importer.Report
}

func newReportStore() *reportStore {
	return &reportStore{m: map[string]*importer.Report{}}
}

func (s *reportStore) put(r *importer.Report) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	s.m[id] = r
	return id
}

func (s *reportStore) get(id string) *importer.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[id]
}

func newRouter(token string, port int, st *reportStore) http.Handler {
	mux := http.NewServeMux()
	a := &app{store: st, token: token, port: port}
	a.register(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, healthInfo{
			App: AppName, Version: AppVersion, PID: pid(), Token: token,
		})
	})
	mux.Handle("/", spaHandler())
	return mux
}

type app struct {
	store *reportStore
	token string
	port  int
}

func (a *app) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"app": AppName, "version": AppVersion, "build": BuildStamp,
			"port": a.port, "data_dir": dataDir, "has_data": len(a.store.m) > 0,
		})
	})
	mux.HandleFunc("POST /api/v1/import", a.handleImport)
	mux.HandleFunc("POST /api/v1/export", a.handleExport)
	mux.HandleFunc("GET /api/v1/item", a.handleItem)
}

// itemJSON ringkasan item untuk picker (tanpa baris transaksi).
type itemJSON struct {
	Key      string  `json:"key"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	SubIo    string  `json:"sub_io"`
	Location string  `json:"location"`
	Lot      string  `json:"lot"`
	Uom      string  `json:"uom"`
	BegBal   string  `json:"beg_bal"`
	EndBal   string  `json:"end_bal"`
	Rows     int     `json:"rows"`
	QtyIn    float64 `json:"qty_in"`
	QtyOut   float64 `json:"qty_out"`
	// Trans diisi hanya saat expand satu item.
	Trans [][]string `json:"trans,omitempty"`
}

func (a *app) handleImport(w http.ResponseWriter, r *http.Request) {
	const maxUpload = 200 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "upload terlalu besar / tidak valid: "+err.Error(), http.StatusBadRequest)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file tidak ditemukan: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()
	name := hdr.Filename
	if name == "" {
		name = "upload.xlsx"
	}
	rep, err := importer.LoadReader(name, file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(rep.Items) == 0 {
		http.Error(w, "tidak ada grup item terdeteksi — pastikan ini laporan Detail Item Transaksi PKM", http.StatusBadRequest)
		return
	}
	id := a.store.put(rep)
	items := make([]itemJSON, 0, len(rep.Items))
	for _, it := range rep.Items {
		items = append(items, itemJSON{
			Key: it.Key(), Code: it.Code, Name: it.Name, SubIo: it.SubIo,
			Location: it.Location, Lot: it.Lot, Uom: it.Uom,
			BegBal: it.BegBal, EndBal: it.EndBal,
			Rows: len(it.Trans), QtyIn: it.QtyInTotal(), QtyOut: it.QtyOutTotal(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "source": rep.Source, "sheet": rep.Sheet,
		"num_items": rep.NumItems, "num_groups": len(rep.Items),
		"items": items,
	})
}

// handleItem mengembalikan seluruh baris transaksi satu item (untuk expand).
func (a *app) handleItem(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	key := r.URL.Query().Get("key")
	rep := a.store.get(id)
	if rep == nil {
		http.Error(w, "sesi import tidak ditemukan — import ulang file", http.StatusBadRequest)
		return
	}
	it := rep.FindItem(key)
	if it == nil {
		http.Error(w, "item tidak ditemukan", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "trans": it.Trans})
}

// handleExport body JSON: {"id":"...","keys":[...],"excludeADZPH":true,
// "excludeBPBPH":true,"skipNoTx":true,"onlyRMB":true,"collapseGroups":false}
// Default: ADZPH & BPBPH dibuang, item tanpa mutasi in/out dilewati, hanya
// item ber-"RMB." diexport, grouping tidak di-collapse. Pointer bool agar bisa
// membedakan "tidak dikirim" (→ default) dari eksplisit false.
func (a *app) handleExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID             string   `json:"id"`
		Keys           []string `json:"keys"`
		ExcludeADZPH   *bool    `json:"excludeADZPH"`
		ExcludeBPBPH   *bool    `json:"excludeBPBPH"`
		SkipNoTx       *bool    `json:"skipNoTx"`
		OnlyRMB        *bool    `json:"onlyRMB"`
		CollapseGroups *bool    `json:"collapseGroups"`
		SplitRM        *bool    `json:"splitRM"`
		RM1            []string `json:"rm1"`
		RM2            []string `json:"rm2"`
		ExcludeCodes   []string `json:"excludeCodes"`
		ShowFormula    *bool    `json:"showFormula"`
	}
	if err := readJSONBody(r, &req); err != nil {
		http.Error(w, "body tidak valid: "+err.Error(), http.StatusBadRequest)
		return
	}
	rep := a.store.get(req.ID)
	if rep == nil {
		http.Error(w, "sesi import tidak ditemukan — import ulang file", http.StatusBadRequest)
		return
	}
	var selected []*importer.Item
	for _, k := range req.Keys {
		if it := rep.FindItem(k); it != nil {
			selected = append(selected, it)
		}
	}
	if len(selected) == 0 {
		http.Error(w, "tidak ada item tercentang", http.StatusBadRequest)
		return
	}
	base := "pkm-detail"
	if rep.Source != "" {
		base = strings.TrimSuffix(rep.Source, filepath.Ext(rep.Source))
		if base == "" {
			base = "pkm-detail"
		}
	}
	// Default: ADZPH & BPBPH dibuang, item tanpa mutasi in/out dilewati,
	// hanya item ber-"RMB." diexport, grouping tidak di-collapse.
	excludeADZPH := true
	if req.ExcludeADZPH != nil {
		excludeADZPH = *req.ExcludeADZPH
	}
	excludeBPBPH := true
	if req.ExcludeBPBPH != nil {
		excludeBPBPH = *req.ExcludeBPBPH
	}
	skipNoTx := true
	if req.SkipNoTx != nil {
		skipNoTx = *req.SkipNoTx
	}
	onlyRMB := true
	if req.OnlyRMB != nil {
		onlyRMB = *req.OnlyRMB
	}
	collapseGroups := false
	if req.CollapseGroups != nil {
		collapseGroups = *req.CollapseGroups
	}
	splitRM := false
	if req.SplitRM != nil {
		splitRM = *req.SplitRM
	}
	showFormula := false
	if req.ShowFormula != nil {
		showFormula = *req.ShowFormula
	}
	// Prefix Ref IO default per sheet RM (hanya dipakai bila SplitRM aktif &
	// daftar dari UI kosong).
	rm1 := req.RM1
	if len(rm1) == 0 {
		rm1 = []string{"PK1", "PK2", "PK3", "PK8"}
	}
	rm2 := req.RM2
	if len(rm2) == 0 {
		rm2 = []string{"PK5", "PK6", "PK7"}
	}
	opts := exporter.Options{
		ExcludeADZPH: excludeADZPH, ExcludeBPBPH: excludeBPBPH,
		SkipNoTx: skipNoTx, OnlyRMB: onlyRMB, CollapseGroups: collapseGroups,
		SplitRM: splitRM, RM1: rm1, RM2: rm2,
		ExcludeCodes: req.ExcludeCodes, ShowFormula: showFormula,
	}
	if err := exporter.Serve(w, rep, selected, base, opts); err != nil {
		http.Error(w, "gagal membuat file: "+err.Error(), http.StatusInternalServerError)
	}
}

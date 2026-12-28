package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

type stateResp struct {
	Eq     map[string]float64 `json:"eq"`
	Volume volumeResp         `json:"volume"`
}

type volumeResp struct {
	Pct int `json:"pct"`
}

func (s *Server) hState(w http.ResponseWriter, r *http.Request) {
	dev := s.localDev()
	c, err := s.readCtl(dev)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stateResp{Eq: ctlToMap(c), Volume: volumeResp{Pct: s.getVolume(dev)}})
}

func (s *Server) hEQ(w http.ResponseWriter, r *http.Request) {
	dev := s.localDev()
	var in map[string]interface{}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if len(in) == 0 {
		writeErr(w, http.StatusBadRequest, "empty body")
		return
	}
	mu := s.devLock(dev.ID)
	mu.Lock()
	defer mu.Unlock()
	cur, err := s.readCtl(dev)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	next, err := ctlApply(cur, in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.writeCtl(dev, next); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"eq": ctlToMap(next)})
}

func (s *Server) hRoute(w http.ResponseWriter, r *http.Request) {
	dev := s.localDev()
	moved, err := s.routeRepair(dev)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if moved == nil {
		moved = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"moved": moved})
}

func (s *Server) hVolume(w http.ResponseWriter, r *http.Request) {
	dev := s.localDev()
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, volumeResp{Pct: s.getVolume(dev)})
		return
	}
	var body struct {
		Pct *float64 `json:"pct"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.Pct == nil {
		writeErr(w, http.StatusBadRequest, `expected {"pct":0..100}`)
		return
	}
	pct, err := s.setVolume(dev, int(*body.Pct))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, volumeResp{Pct: pct})
}

func (s *Server) hIndex(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(miniHTML)
	default:
		writeErr(w, http.StatusNotFound, fmt.Sprintf("no route %s", r.URL.Path))
	}
}

func (s *Server) newMux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/state", s.hState)
	m.HandleFunc("POST /api/eq", s.hEQ)
	m.HandleFunc("POST /api/route", s.hRoute)
	m.HandleFunc("GET /api/volume", s.hVolume)
	m.HandleFunc("POST /api/volume", s.hVolume)
	m.HandleFunc("GET /", s.hIndex)
	return m
}

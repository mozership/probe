// Command register-server keeps a value, which a PUT of {"name": ...}
// replaces and a GET gives as {"name": ...}, for the end-to-end tests of
// the consistency action.
//
// /fresh keeps it as one value should: a GET gives the last PUT. /stale
// answers a GET from a cache that is one PUT behind, as a cache that is not
// cleared when the value changes does, so a GET after two PUTs gives the
// first.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"sync"
)

// register is a value, and the one it replaced.
type register struct {
	mu        sync.Mutex
	cur, prev any
	stale     bool
}

func (r *register) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch req.Method {
	case http.MethodPut:
		var body struct {
			Name any `json:"name"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.prev, r.cur = r.cur, body.Name
		reply(w, map[string]any{"name": r.cur})
	case http.MethodGet:
		if r.stale {
			reply(w, map[string]any{"name": r.prev})
			return
		}
		reply(w, map[string]any{"name": r.cur})
	default:
		http.Error(w, "GET or PUT", http.StatusMethodNotAllowed)
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8092", "address to listen on")
	flag.Parse()

	http.Handle("/fresh", &register{})
	http.Handle("/stale", &register{stale: true})

	// Listen first and say so, so that a step can wait for the line.
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", ln.Addr())
	log.Fatal(http.Serve(ln, nil))
}

func reply(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

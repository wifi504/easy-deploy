package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
)

func (a *App) events(w http.ResponseWriter, r *http.Request) error {
	f, ok := w.(http.Flusher)
	if !ok {
		return errors.New("SSE 不可用")
	}
	cursor, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if h := r.Header.Get("Last-Event-ID"); h != "" {
		cursor, _ = strconv.ParseInt(h, 10, 64)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	fmt.Fprint(w, ": connected\n\n")
	f.Flush()
	for {
		var minimum, maximum int64
		if err := a.Store.DB.QueryRow("SELECT COALESCE(MIN(id),0),COALESCE(MAX(id),0) FROM events").Scan(&minimum, &maximum); err != nil {
			return nil
		}
		if cursor > maximum || cursor != 0 && cursor < minimum-1 {
			reset := model.Event{ID: maximum, Type: "reset", At: time.Now().UTC()}
			body, _ := json.Marshal(reset)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", maximum, body)
			cursor = maximum
		}
		events, err := a.Store.Events(cursor)
		if err != nil {
			return nil
		}
		for _, e := range events {
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.ID, b)
			cursor = e.ID
		}
		fmt.Fprint(w, ": heartbeat\n\n")
		f.Flush()
		select {
		case <-r.Context().Done():
			return nil
		case <-tick.C:
		}
	}
}

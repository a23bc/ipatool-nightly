package guisession

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	cookiejar "github.com/juju/persistent-cookiejar"
)

type Jar struct {
	*cookiejar.Jar
	store  *Store
	saveMu sync.Mutex
}

// These fields are the persistent-cookiejar v1 JSON format. Retain HostOnly
// explicitly: AllCookies alone loses it and would widen host-only cookies.
type entry struct {
	Name, Value, Domain, Path, CanonicalHost string
	Secure, HttpOnly, Persistent, HostOnly   bool
	Expires                                  time.Time
}

func NewJar(store *Store) (*Jar, error) {
	jar, err := cookiejar.New(&cookiejar.Options{NoPersist: true})
	if err != nil {
		return nil, err
	}
	result := &Jar{Jar: jar, store: store}
	data, err := store.load("cookies.enc")
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	defer clear(data)
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, errors.New("invalid encrypted cookie record")
	}
	for _, e := range entries {
		if !e.Persistent || !e.Expires.After(time.Now()) {
			continue
		}
		if e.CanonicalHost == "" || e.Path == "" {
			return nil, fmt.Errorf("invalid encrypted cookie origin")
		}
		c := &http.Cookie{Name: e.Name, Value: e.Value, Domain: e.Domain, Path: e.Path, Secure: e.Secure, HttpOnly: e.HttpOnly, Expires: e.Expires}
		if e.HostOnly {
			c.Domain = ""
		}
		jar.SetCookies(&url.URL{Scheme: "https", Host: e.CanonicalHost, Path: e.Path}, []*http.Cookie{c})
	}
	return result, nil
}

// The GUI holds an exclusive per-account lease for each invocation, so this
// snapshot cannot overwrite cookies saved by another GUI command.
func (j *Jar) Save() error {
	j.saveMu.Lock()
	defer j.saveMu.Unlock()
	data, err := j.Jar.MarshalJSON()
	if err != nil {
		return err
	}
	defer clear(data)
	return j.store.save("cookies.enc", data)
}

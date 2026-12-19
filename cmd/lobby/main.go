// Command lobby is the multiplayer relay server: clients connect with the
// server secret, create or join a lobby, and every game message goes
// through here. It never simulates and needs no game data.
//
//	lobby -listen :7480 -secret-file /etc/open-nations/secret
//	lobby -listen :7480 -tls-cert cert.pem -tls-key key.pem # secret in OPEN_NATIONS_SECRET
//	lobby -saves /var/lib/open-nations/saves                # keep saved network games
//
// Without -tls-cert/-tls-key it serves plain HTTP and expects a TLS
// reverse proxy in front (use -trust-proxy there); clients only send the
// secret over wss://, or ws:// to localhost.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/version"
)

func main() {
	listen := flag.String("listen", ":7480", "address to listen on")
	secretFile := flag.String("secret-file", "", "file holding the server secret (else $OPEN_NATIONS_SECRET)")
	certFile := flag.String("tls-cert", "", "TLS certificate (PEM); with -tls-key serves wss:// directly")
	keyFile := flag.String("tls-key", "", "TLS private key (PEM)")
	trustProxy := flag.Bool("trust-proxy", false, "take client addresses from X-Forwarded-For (behind a reverse proxy)")
	maxLobbies := flag.Int("max-lobbies", 64, "most lobbies at once")
	maxConns := flag.Int("max-conns", 256, "most connections at once")
	grace := flag.Duration("grace", netproto.Grace*time.Second, "how long a dropped player may rejoin before the AI takes over")
	saves := flag.String("saves", "", "directory of the saved network games (empty: players cannot save)")
	autosave := flag.Duration("autosave", 5*time.Minute, "autosave interval of a running game with -saves (0: off)")
	maxSaves := flag.Int("max-saves", 100, "most saves kept with -saves; the oldest autosave makes room")
	versionFlag := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *versionFlag {
		fmt.Println("open-nations-lobby", version.String())
		return
	}

	secret, err := readSecret(*secretFile)
	if err != nil {
		log.Fatal(err)
	}
	if (*certFile == "") != (*keyFile == "") {
		log.Fatal("lobby: -tls-cert and -tls-key go together")
	}
	if *saves != "" {
		if err := checkSaveDir(*saves); err != nil {
			log.Fatalf("lobby: -saves: %v", err)
		}
	}
	srv := lobby.New(lobby.Config{Secret: secret, TrustProxy: *trustProxy, MaxLobbies: *maxLobbies, MaxConns: *maxConns, Grace: *grace,
		Saves: *saves, Autosave: *autosave, MaxSaves: *maxSaves})
	if srv.Storage() {
		log.Printf("lobby: saves in %s (autosave every %s, at most %d)", *saves, *autosave, *maxSaves)
	}
	hs := &http.Server{Addr: *listen, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	if *certFile != "" {
		log.Printf("lobby: listening on %s (TLS)", *listen)
		err = hs.ListenAndServeTLS(*certFile, *keyFile)
	} else {
		log.Printf("lobby: listening on %s (plain HTTP: put a TLS proxy in front unless clients are local)", *listen)
		err = hs.ListenAndServe()
	}
	log.Fatal(err)
}

func readSecret(file string) (string, error) {
	s := os.Getenv("OPEN_NATIONS_SECRET")
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		s = string(b)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("lobby: no secret: set -secret-file or OPEN_NATIONS_SECRET")
	}
	if len(s) < lobby.MinSecret {
		return "", fmt.Errorf("lobby: the secret must be at least %d bytes", lobby.MinSecret)
	}
	return s, nil
}

// checkSaveDir makes sure the save directory exists and is writable, so
// a misconfigured volume fails at start rather than at the first save.
func checkSaveDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

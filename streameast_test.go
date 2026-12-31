package main

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestParseGames(t *testing.T) {
	f, err := os.Open("testdata/nba-streams.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := html.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	final, _ := url.Parse("https://v2.streameast.ga/nba-streams/")
	games := parseGames(doc, final)
	if len(games) != 2 {
		t.Fatalf("got %d games, want 2: %+v", len(games), games)
	}
	g := games[0]
	want := Game{
		ID:     "47191",
		ESPNID: "401909089",
		Path:   "/nba/philadelphia-76ers-vs-new-york-knicks-4/",
		Home: Team{
			Name: "Philadelphia 76ers", Short: "76ers", Score: "88",
			Logo:     "https://a.espncdn.com/i/teamlogos/nba/500/phi.png",
			LogoDark: "https://a.espncdn.com/i/teamlogos/nba/500-dark/phi.png",
		},
		Away: Team{
			Name: "New York Knicks", Short: "Knicks", Score: "86",
			Logo:     "https://a.espncdn.com/i/teamlogos/nba/500/ny.png",
			LogoDark: "https://a.espncdn.com/i/teamlogos/nba/500-dark/ny.png",
		},
		Start: 1792537200, Live: true, Status: "4th",
	}
	if g != want {
		t.Errorf("first game:\n got %+v\nwant %+v", g, want)
	}
}

func TestParseGamesPro(t *testing.T) {
	card := func(path, attrs string) string {
		return `<div class="m-card m-card--live" ` + attrs + `><a class="m-card__link" href="` + path + `"></a></div>`
	}
	doc, err := html.Parse(strings.NewReader(
		card("/nba/free/", "") + card("/nba/pro/", `data-pro-only="1"`) + card("/nba/off/", `data-pro-only="0"`)))
	if err != nil {
		t.Fatal(err)
	}
	final, _ := url.Parse("https://v2.streameast.ga/nba-streams/")
	games := parseGames(doc, final)
	if len(games) != 3 {
		t.Fatalf("got %d games, want 3", len(games))
	}
	for _, g := range games {
		if want := g.Path == "/nba/pro/"; g.Pro != want {
			t.Errorf("%s: Pro = %v, want %v", g.Path, g.Pro, want)
		}
	}
}

func TestServerOf(t *testing.T) {
	path := "/nba/philadelphia-76ers-vs-new-york-knicks-4/"
	for rawURL, want := range map[string]int{
		"https://v2.streameast.ga" + path + "2":  2,
		"https://v2.streameast.ga" + path + "3/": 3,
		"https://v2.streameast.ga" + path:        0,
		"https://v2.streameast.ga/connect.php":   0,
	} {
		if got := serverOf(path, rawURL); got != want {
			t.Errorf("serverOf(%q) = %d, want %d", rawURL, got, want)
		}
	}
}

func TestAllowedNavigation(t *testing.T) {
	site, _ := url.Parse("https://v2.streameast.ga")
	path := "/nba/philadelphia-76ers-vs-new-york-knicks-4/"
	for target, want := range map[string]bool{
		"https://v2.streameast.ga" + path + "2":                         true,
		"https://v2.streameast.ga/connect.php?redirect=%2Fnba%2F":       true,
		"https://auth.streamea.st/SsoHandoff.php?h=v2.streameast.ga":    true,
		"https://v2.streameast.ga/nhl/boston-bruins-vs-dallas-stars-1/": false,
		"https://v2.streameast.ga/buy-premium/":                         false,
		"https://ll.reliedhounder.com/x":                                false,
		"itms-apps://apps.apple.com/app/1":                              false,
	} {
		if got := allowedNavigation(site, path, target); got != want {
			t.Errorf("allowedNavigation(%q) = %v, want %v", target, got, want)
		}
	}
}

package main

import "strings"

const (
	modeFull       = "full"
	modeDriverless = "driverless"

	driverlessProxyAddr = "socks=127.0.0.1:10808"
	driverlessProxyURL  = "socks5://127.0.0.1:10808"
)

type strategy struct {
	ID     string
	Name   string
	Mode   string
	Engine string
	Args   []string
}

var fullStrategies = []strategy{
	{
		ID:     "gdpi-5",
		Name:   "GoodbyeDPI (-5)",
		Mode:   modeFull,
		Engine: "goodbyedpi",
		Args:   []string{"-5"},
	},
	{
		ID:     "gdpi-9",
		Name:   "GoodbyeDPI (-9)",
		Mode:   modeFull,
		Engine: "goodbyedpi",
		Args:   []string{"-9"},
	},
	{
		ID:     "gdpi-5-frag",
		Name:   "GoodbyeDPI (-5 reverse-frag)",
		Mode:   modeFull,
		Engine: "goodbyedpi",
		Args:   []string{"-5", "-e", "1", "--reverse-frag", "--wrong-seq"},
	},
	{
		ID:     "gdpi-5-ttl",
		Name:   "GoodbyeDPI (-5 ttl 5)",
		Mode:   modeFull,
		Engine: "goodbyedpi",
		Args:   []string{"-5", "-e", "2", "--set-ttl", "5"},
	},
	{
		ID:     "zapret-discord-1",
		Name:   "zapret (Discord + QUIC fake/split2)",
		Mode:   modeFull,
		Engine: "zapret",
		Args: []string{
			"--wf-tcp=80,443", "--wf-udp=443,50000-50100",
			"--filter-udp=443", "--dpi-desync=fake", "--dpi-desync-repeats=6", "--new",
			"--filter-udp=50000-50100", "--dpi-desync=fake", "--dpi-desync-any-protocol", "--dpi-desync-cutoff=d3", "--new",
			"--filter-tcp=443", "--dpi-desync=fake,split2", "--dpi-desync-fooling=badseq", "--dpi-desync-repeats=6", "--dpi-desync-split-pos=1",
		},
	},
	{
		ID:     "zapret-discord-2",
		Name:   "zapret (multisplit sniext + QUIC)",
		Mode:   modeFull,
		Engine: "zapret",
		Args: []string{
			"--wf-tcp=80,443", "--wf-udp=443,50000-50100",
			"--filter-udp=443", "--dpi-desync=fake", "--dpi-desync-repeats=6", "--new",
			"--filter-tcp=443", "--dpi-desync=multisplit", "--dpi-desync-split-pos=1,sniext+1", "--dpi-desync-fooling=badseq,md5sig",
		},
	},
	{
		ID:     "zapret-discord-3",
		Name:   "zapret (fake/disorder2 autottl + QUIC)",
		Mode:   modeFull,
		Engine: "zapret",
		Args: []string{
			"--wf-tcp=80,443", "--wf-udp=443,50000-50100",
			"--filter-udp=443", "--dpi-desync=fake", "--dpi-desync-repeats=6", "--new",
			"--filter-tcp=443", "--dpi-desync=fake,disorder2", "--dpi-desync-autottl=2", "--dpi-desync-repeats=6",
		},
	},
}

var driverlessStrategies = []strategy{
	{
		ID:     "byedpi-split",
		Name:   "ByeDPI (split + disorder + tlsrec)",
		Mode:   modeDriverless,
		Engine: "byedpi",
		Args:   []string{"--ip", "127.0.0.1", "--port", "10808", "--split", "1", "--disorder", "1", "--tlsrec", "1+s"},
	},
	{
		ID:     "byedpi-oob",
		Name:   "ByeDPI (oob + tlsrec)",
		Mode:   modeDriverless,
		Engine: "byedpi",
		Args:   []string{"--ip", "127.0.0.1", "--port", "10808", "--oob", "1", "--tlsrec", "1+s"},
	},
	{
		ID:     "byedpi-fake",
		Name:   "ByeDPI (fake ttl 5 + split)",
		Mode:   modeDriverless,
		Engine: "byedpi",
		Args:   []string{"--ip", "127.0.0.1", "--port", "10808", "--fake", "-1", "--ttl", "5", "--split", "1"},
	},
	{
		ID:     "byedpi-disoob",
		Name:   "ByeDPI (disoob + tlsrec)",
		Mode:   modeDriverless,
		Engine: "byedpi",
		Args:   []string{"--ip", "127.0.0.1", "--port", "10808", "--disoob", "1", "--tlsrec", "1+s"},
	},
}

func strategiesForMode(mode string) []strategy {
	if mode == modeDriverless {
		return driverlessStrategies
	}
	return fullStrategies
}

func findStrategyByID(mode, id string) (strategy, bool) {
	if id == "" {
		return strategy{}, false
	}
	for _, s := range strategiesForMode(mode) {
		if s.ID == id {
			return s, true
		}
	}
	return strategy{}, false
}

func scoreResults(results []probeResult) int {
	score := 0
	for _, r := range results {
		if !r.OK {
			continue
		}
		score += 10
		h := strings.ToLower(r.Host)
		if strings.Contains(h, "discord.com") {
			score += 5
		} else if strings.Contains(h, "riotgames.com") {
			score += 3
		}
	}
	return score
}

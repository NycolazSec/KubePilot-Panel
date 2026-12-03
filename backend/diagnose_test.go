package main

import (
	"strings"
	"testing"
)

func ids(fs []diagFinding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return strings.Join(out, ",")
}

func TestDiagnose(t *testing.T) {
	crashed := State{Status: "crashed", Reason: "CrashLoopBackOff back-off restarting (exit code 1)"}
	cases := []struct {
		name  string
		lines []string
		st    State
		exit  *lastExit
		want  string // finding IDs, in order
		title string // part of the first finding's title (English)
	}{
		{"OOM killed", []string{"[12:00:00 INFO]: Done (3.2s)!"}, State{Status: "running", Restarts: 1}, &lastExit{Reason: "OOMKilled", Code: 137}, "oom-killed", "out of memory"},
		{"Java version", []string{"Error: LinkageError occurred while loading main class io.papermc.paperclip.Main",
			"java.lang.UnsupportedClassVersionError: io/papermc/paperclip/Main has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to 61.0"},
			crashed, &lastExit{Code: 1}, "java-version", "Java 21"},
		{"plugin needing another", []string{
			"\x1b[31m[12:00:01 ERROR]: Could not load 'plugins/Essentials.jar' in folder 'plugins'\x1b[0m",
			"org.bukkit.plugin.UnknownDependencyException: Unknown/missing dependency plugins: [Vault]. Please download and install these plugins to run 'Essentials'."},
			State{Status: "running"}, nil, "plugin-dependency,plugin-load", "Vault"},
		{"port taken", []string{"[12:00:00 WARN]: **** FAILED TO BIND TO PORT!", "[12:00:00 WARN]: The exception was: java.net.BindException: Address already in use"}, crashed, nil, "port-in-use", "already in use"},
		{"python module", []string{"Traceback (most recent call last):", "  File \"/home/container/main.py\", line 3, in <module>", "    import discord", "ModuleNotFoundError: No module named 'discord'"}, crashed, nil, "python-module", "discord"},
		{"discord token", []string{"2026-12-02T10:00:00.123456789Z discord.errors.LoginFailure: Improper token has been passed."}, crashed, nil, "discord-token", "token"},
		{"private network", []string{"Error: connect ECONNREFUSED 192.168.1.20:3306"}, crashed, nil, "private-network", "192.168.1.20"},
		{"another of the owner's servers", []string{"Error: connect ECONNREFUSED 10.43.12.7:2333"}, State{Status: "running"}, nil, "connection-refused", "refused"},
		{"connection refused elsewhere", []string{"Error: connect ECONNREFUSED 203.0.113.9:2333"}, State{Status: "running"}, nil, "connection-refused", "refused"},
		{"unknown exception", []string{"[12:00:00 ERROR]: java.lang.IllegalStateException: Something odd"}, crashed, &lastExit{Code: 1}, "exception", "IllegalStateException"},
		{"nothing known", []string{"starting", "bye"}, crashed, &lastExit{Code: 3}, "exit", "exit code 3"},
		{"crashed, exit unknown", []string{"bye"}, crashed, nil, "exit", "The server crashed"},
		{"clean stop", []string{"Stopping server"}, State{Status: "offline"}, &lastExit{Code: 143}, "", ""},
		{"a little lag isn't a finding", []string{"Can't keep up! Is the server overloaded? Running 2500ms", "Can't keep up! Is the server overloaded? Running 2100ms"}, State{Status: "running"}, nil, "", ""},
		{"lag", []string{"Can't keep up! Is the server overloaded? Running 2500ms", "Can't keep up! Is the server overloaded? Running 2100ms", "Can't keep up! Is the server overloaded? Running 5000ms"}, State{Status: "running"}, nil, "lag", "keep up"},
		{"a base64 token isn't EACCES", []string{"INFO 1 --- [Lavalink] YoutubeAccessTokenTracker : new one is CgswX0JXSmxGSURTNCiWncLYBjeaccesIsCgJGUhImEiISIAsM"}, State{Status: "running"}, nil, "", ""},
		{"an exception while it runs isn't a crash", []string{"java.io.IOException: UT002002: Channel is closed"}, State{Status: "running"}, nil, "", ""},
		{"file permission", []string{"PermissionError: [Errno 13] Permission denied: '/home/container/data.json'"}, crashed, nil, "permission", "Permission"},
		{"fabric mod", []string{" - Mod 'Sodium Extra' (sodium-extra) 0.5.1 requires any version of sodium, which is missing!"}, crashed, nil, "mod-dependency", "Sodium Extra needs any version of sodium"},
		{"discord.js token", []string{"Error [TokenInvalid]: An invalid token was provided."}, crashed, nil, "discord-token", "token"},
		{"image", nil, State{Status: "crashed", Reason: "ImagePullBackOff Back-off pulling image \"nope:1\""}, nil, "image", "image"},
	}
	for _, c := range cases {
		got := diagnose("en", c.lines, c.st, c.exit)
		if ids(got) != c.want {
			t.Errorf("%s: findings %q, want %q (%+v)", c.name, ids(got), c.want, got)
			continue
		}
		if c.title != "" && !strings.Contains(got[0].Title, c.title) {
			t.Errorf("%s: title %q lacks %q", c.name, got[0].Title, c.title)
		}
		for _, f := range got {
			if f.Cause == "" || f.Fix == "" || strings.Contains(f.Title+f.Cause+f.Fix, "%!") {
				t.Errorf("%s: incomplete finding %+v", c.name, f)
			}
			for _, e := range f.Evidence {
				if strings.ContainsRune(e, 0x1b) {
					t.Errorf("%s: colours left in the evidence: %q", c.name, e)
				}
			}
		}
	}

	// French, with the rule's argument
	fr := diagnose("fr", []string{"java.lang.UnsupportedClassVersionError: x (class file version 69.0)"}, crashed, nil)
	if len(fr) != 1 || fr[0].Title != "Mauvaise version de Java : Java 25 ou plus récent est nécessaire" {
		t.Fatalf("fr: %+v", fr)
	}
	// every rule's texts are translated (the i18n test checks msg(...) too, this keeps the table honest)
	for _, r := range diagRules {
		for _, m := range []string{r.title, r.cause, r.fix} {
			if catalogs["fr"][m] == "" {
				t.Errorf("rule %s: no French for %q", r.id, m)
			}
		}
	}
}

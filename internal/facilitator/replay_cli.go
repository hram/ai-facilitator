package facilitator

import (
	"os"
)

func ReplayCommand(args []string) {
	require(len(args) >= 1 && (len(args)-1)%2 == 0, "replay файл.jsonl [--db файл] [--analyst real|файл] [--arbiter real|файл]")
	opts := map[string]string{}
	for i := 1; i < len(args); i += 2 {
		k := args[i]
		require(one(k, "--db", "--analyst", "--arbiter") && opts[k] == "" && args[i+1] != "", "Проверьте параметры replay")
		opts[k] = args[i+1]
	}
	require(opts["--arbiter"] == "" || opts["--analyst"] != "", "Для --arbiter нужен --analyst")
	es := events(args[0])
	m := models{modelFor(opts["--analyst"], false), modelFor(opts["--arbiter"], true)}
	j := open(opts["--db"])
	defer closeResource(j)
	replay(j, es, m, policyEnv(), zone(), os.Stdout)
}

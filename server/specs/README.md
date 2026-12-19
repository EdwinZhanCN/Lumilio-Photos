# TLA+ specifications

TLA+ models of the server's concurrent state machines: each directory is one
machine (named as in `internal/kernel/table/tabletest/machines/`), with its
module and its TLC configurations. A configuration either checks with no
error (`pass`: the model of the code holds its invariants and properties) or
must report a violation (`fail`: a variant the model has to catch, such as a
table with a guard missing). `verdicts.tsv` lists every configuration that
runs and its expected verdict.

```sh
task server:tlc                          # every configuration (long)
task server:tlc MODELS="agent-run trash-claim"   # some models
```

`task server:tlc` needs Java 11 or newer; it downloads the pinned
`tla2tools.jar` into `.cache/tla/` and runs `check.sh`, which exits non-zero
when a verdict differs from `verdicts.tsv` or a run gives none.
`people-rebuild/Wide.cfg` and the `All.cfg` configurations of
`repository-entry`, `restore-assets-operation` and `trash-assets-operation`
are larger state spaces that are not in the table; run them by hand with
TLC when a change touches those machines.

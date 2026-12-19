---------------------------- MODULE AssetStack ----------------------------
\* The machine `asset-stack` (migration/design/machines/asset-stack.md): the
\* rows of asset_stacks with their members, and every transaction that
\* writes them.  One action is one atomic step: a handler's read, a writer
\* transaction (DESIGN 6.1: load, decide, apply in one body, 6.2), a
\* withdrawal, a crash, or a transaction of another machine that changes
\* what a stack is made of (metadata read, trash, restore, purge, removal
\* of a Repository).  L: /opt/legacy/server/internal/stacks/service.go.
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    NItems,      \* media items are 1..NItems; the order is capture time and file sequence
    ItemScope,   \* [item -> scope]: owner and Repository of an item, as one value
    Group,       \* [item -> burst group, 0 = none]: the frames that share a burst id or a camera and prefix
    GroupKind,   \* <<"exif" | "time", ...>> by group
    Initial,     \* the items whose metadata is read at the start; the others are `pending`
    Merges,      \* <<[t, s, live], ...>>: pairs that detection merges into item t (RAW+JPEG; live photo)
    Reqs,        \* <<request, ...>>: create / remove / detect / pipe
    MaxStacks,   \* stack ids a behaviour may use; an id is never used twice
    MaxRuns,     \* runs of one request
    MaxEnv,      \* trash, restore, purge, reprocess and Repository removals in a behaviour
    Env,         \* which of them: subset of {"trash", "purge", "repo", "reprocess"}
    MaxCrash,
    Quiesce      \* amendment 071, remedy (a): a stack stage applies only when no first metadata read is outstanding

VARIABLES
    db,       \* the catalog: items, stacks, and the owners whose event revision the last step advanced
    pc,       \* per request: idle / queued (submitted to the writer)
    snap,     \* per request: what the handler or the dispatcher read before it submitted
    out,      \* per request: the last answer
    runs, envn, crashes,
    gen,      \* per item: the analyze fence of its asset (asset_pipeline_state)
    step      \* the event of the last step (history, for the action properties)

vars == <<db, pc, snap, out, runs, envn, crashes, gen, step>>

Items   == 1..NItems
Slack   == 3
Stacks  == 1..(MaxStacks + Slack)
Scopes  == {ItemScope[i] : i \in Items}
RIds    == 1..Len(Reqs)
NoKey   == <<0, 0>>
NoScope == "-"
Range(q) == {q[j] : j \in 1..Len(q)}

RECURSIVE Asc(_)
Asc(S) == IF S = {} THEN <<>>
          ELSE LET m == CHOOSE x \in S : \A y \in S : x <= y IN <<m>> \o Asc(S \ {m})

\* ---------------------------------------------------------------- the catalog
StackOf(d, i) == IF \E s \in Stacks : i \in Range(d.mem[s])
                 THEN CHOOSE s \in Stacks : i \in Range(d.mem[s]) ELSE 0

Clean(d)   == [d EXCEPT !.bumped = {}, !.hit = FALSE]
Bump(d, o) == [d EXCEPT !.bumped = @ \cup {o}]           \* markEventFactsChanged in the same transaction (INV-22)

WithoutItems(d, I) ==
    [d EXCEPT !.mem = [x \in Stacks |-> SelectSeq(d.mem[x], LAMBDA j : j \notin I)]]

\* The schema, not a guard: asset_stack_members.media_item_id is the primary key.
AddMembers(d, s, ms) ==
    IF \E i \in Range(ms) : StackOf(d, i) # 0 THEN [d EXCEPT !.hit = TRUE]
    ELSE [d EXCEPT !.mem[s] = @ \o ms]

\* ON DELETE CASCADE of a media item: its membership goes, a cover that named it is NULL.
DeleteItem(d, i) ==
    [WithoutItems(d, {i}) EXCEPT !.ist[i] = "gone",
                                 !.cover = [x \in Stacks |-> IF d.cover[x] = i THEN 0 ELSE d.cover[x]]]

\* normalize (L:393-459).  Positions are the order of the sequence, so "compacted" is not a separate fact here.
Normalize(d, s) ==
    IF d.kind[s] = "Absent" THEN d                                              \* Absent x normalize: refused
    ELSE LET kept == SelectSeq(d.mem[s], LAMBDA i : ItemScope[i] = d.scope[s])  \* G4 out-of-scope members are detached (L:404-414)
         IN  IF Len(kept) < 2                                                   \* G5 fewer than 2: dissolved (L:418-429)
             THEN [d EXCEPT !.kind[s] = "Absent", !.mem[s] = <<>>, !.cover[s] = 0,
                            !.key[s] = NoKey, !.scope[s] = NoScope]
             ELSE [d EXCEPT !.mem[s] = kept,
                            !.cover[s] = IF d.cover[s] \in Range(kept) THEN d.cover[s] ELSE kept[1]]   \* G6 cover repaired (L:441-457)

RECURSIVE NormalizeSet(_, _)
NormalizeSet(d, S) == IF S = {} THEN d
                      ELSE LET s == CHOOSE x \in S : TRUE IN NormalizeSet(Normalize(d, s), S \ {s})

\* ---------------------------------------------------------------- create-manual (L:750-818)
CreateFx(d, r) ==
    LET sel   == Reqs[r].sel
        live  == SelectSeq(sel, LAMBDA i : d.ist[i] \in {"active", "trashed"})
        taken == {i \in Range(sel) : StackOf(d, i) # 0}                         \* G1 loaded inside the transaction (DESIGN 6.2, E52)
    IN  IF Len(live) < Len(sel) THEN [d |-> d, out |-> "not-found"]
        ELSE IF Len(live) < 2 THEN [d |-> d, out |-> "invalid"]
        ELSE IF taken # {} THEN [d |-> d, out |-> "conflict"]                    \* manual/burst x create-manual: refused, 409
        ELSE LET s  == d.next
                 d1 == [d EXCEPT !.next = s + 1, !.kind[s] = "manual",
                                 !.scope[s] = ItemScope[live[1]], !.cover[s] = live[1]]
                 d2 == Normalize(AddMembers(d1, s, live), s)
             IN  IF d2.kind[s] = "Absent" THEN [d |-> [d EXCEPT !.hit = d2.hit], out |-> "invalid"]   \* created and dissolved in one transaction (B7)
                 ELSE [d |-> Bump(d2, ItemScope[live[1]]), out |-> "created"]

\* ---------------------------------------------------------------- remove-member (L:855-882)
RemoveFx(d, r) ==
    LET i == Reqs[r].i
        s == StackOf(d, i)                                                      \* G7 the membership is loaded inside the transaction (DESIGN 6.2)
    IN  IF s = 0 THEN [d |-> d, out |-> "not-found"]                             \* Absent x remove-member (E50)
        ELSE [d |-> Bump(Normalize(WithoutItems(d, {i}), s), ItemScope[i]),     \* G10 the owner's event revision advances (L:877)
              out |-> "removed"]

\* ---------------------------------------------------------------- structural-merge (L:475-572, 955-1035)
Replace(q, t, s) ==
    LET idx    == {j \in 1..Len(q) : q[j] \in {t, s}}
        first  == CHOOSE j \in idx : \A k \in idx : j <= k
        marked == [j \in 1..Len(q) |-> IF j = first THEN t ELSE IF q[j] \in {t, s} THEN 0 ELSE q[j]]
    IN  SelectSeq(marked, LAMBDA x : x # 0)

MergeOne(d, m, sc) ==
    LET t  == m.t
        s  == m.s
        st == {StackOf(d, t), StackOf(d, s)} \ {0}
    IN  IF ~(d.ist[t] = "active" /\ d.ist[s] = "active" /\ ItemScope[t] = sc /\ ItemScope[s] = sc) THEN d
        ELSE IF m.live
        THEN IF StackOf(d, t) # 0 /\ StackOf(d, s) # 0 THEN d                    \* G13 two stacked items are never combined (L:979-985)
             ELSE Bump(NormalizeSet(DeleteItem(d, s), st), sc)                  \* the motion item goes; its membership with it
        ELSE IF Cardinality(st) > 1 THEN d                                      \* G8 members span stacks: unchanged (L:513-515)
        ELSE IF st = {} THEN Bump(DeleteItem(d, s), sc)
        ELSE LET x  == CHOOSE x \in st : TRUE
                 d1 == [WithoutItems(d, {t, s}) EXCEPT !.mem[x] = Replace(d.mem[x], t, s)]   \* one shared membership kept (L:517-536)
             IN  Bump(NormalizeSet(DeleteItem(d1, s), {x}), sc)

RECURSIVE MergeAll(_, _, _)
MergeAll(d, k, sc) == IF k > Len(Merges) THEN d ELSE MergeAll(MergeOne(d, Merges[k], sc), k + 1, sc)

\* ---------------------------------------------------------------- detect-burst-new, detect-burst-extend (L:584-748)
Cands(d, sc) == {i \in Items : /\ d.ist[i] = "active" /\ ItemScope[i] = sc /\ Group[i] # 0
                               /\ StackOf(d, i) = 0}                            \* G3 only items in no stack (stacks.sql: asm.media_item_id IS NULL)

Run(C, c) == {e \in C : e >= c /\ \A f \in c..e : f \in C}

GroupClusters(d, sc, g) ==
    LET C == {i \in Cands(d, sc) : Group[i] = g}
    IN  IF GroupKind[g] = "exif"
        THEN IF C = {} THEN {} ELSE {[key |-> <<g, 0>>, set |-> C, min |-> 2]}
        ELSE {[key |-> <<g, c>>, set |-> Run(C, c), min |-> 3] :
                 c \in {c \in C : /\ c - 1 \notin C
                                  /\ Cardinality(Run(C, c)) >= 3}}              \* G14 a run of fewer than 3 frames is no cluster (L:634)

AllClusters(d, sc) == UNION {GroupClusters(d, sc, g) : g \in 1..Len(GroupKind)}

Persist(d, c) ==
    LET ex == {s \in Stacks : d.kind[s] = "burst" /\ d.key[s] = c.key}
        ms == Asc(c.set)
        o  == ItemScope[ms[1]]
    IN  IF ex # {}
        THEN LET s == CHOOSE s \in ex : TRUE                                     \* burst x detect-burst-extend (L:680-707)
             IN  Bump(Normalize(AddMembers(d, s, ms), s), o)
        ELSE IF Cardinality(c.set) < c.min THEN d                                \* G2 3 members, or 2 for an exif key (L:713-719)
        ELSE LET s  == d.next                                                    \* Absent x detect-burst-new (L:722-744)
                 d1 == [d EXCEPT !.next = s + 1, !.kind[s] = "burst", !.key[s] = c.key,
                                 !.scope[s] = o, !.cover[s] = ms[1]]
             IN  Bump(Normalize(AddMembers(d1, s, ms), s), o)

Ord(k) == k[1] * 100 + k[2]
RECURSIVE PersistAll(_, _)
PersistAll(d, CS) == IF CS = {} THEN d
                     ELSE LET c == CHOOSE c \in CS : \A e \in CS : Ord(c.key) <= Ord(e.key)
                          IN  PersistAll(Persist(d, c), CS \ {c})

DetectFx(d, sc) == LET d1 == MergeAll(d, 1, sc) IN PersistAll(d1, AllClusters(d1, sc))

\* The stack stage of the pipeline: the same detection inside the stage's commit (catalog_handlers.go:219-244).
PipeFx(d, r) ==
    LET i  == Reqs[r].i
        sc == ItemScope[i]
    IN  IF snap[r].gen # gen[i] \/ d.ist[i] # "active" THEN [d |-> d, out |-> "stale"]      \* G11 the analyze fence
        ELSE IF Quiesce /\ \E j \in Items : ItemScope[j] = sc /\ d.ist[j] = "pending"      \* G12 (amendment 071, remedy a)
        THEN [d |-> d, out |-> "deferred"]
        ELSE [d |-> DetectFx(d, sc), out |-> "applied"]

\* ---------------------------------------------------------------- actions
Init ==
    /\ db = [ist    |-> [i \in Items |-> IF i \in Initial THEN "active" ELSE "pending"],
             kind   |-> [s \in Stacks |-> "Absent"],
             key    |-> [s \in Stacks |-> NoKey],
             scope  |-> [s \in Stacks |-> NoScope],
             mem    |-> [s \in Stacks |-> <<>>],
             cover  |-> [s \in Stacks |-> 0],
             next   |-> 1,
             bumped |-> {},
             hit    |-> FALSE]
    /\ pc = [r \in RIds |-> "idle"]
    /\ snap = [r \in RIds |-> [stk |-> 0, set |-> {}, gen |-> 0]]
    /\ out = [r \in RIds |-> "none"]
    /\ runs = [r \in RIds |-> 0]
    /\ envn = 0
    /\ crashes = 0
    /\ gen = [i \in Items |-> 0]
    /\ step = [ev |-> "init", r |-> 0]

\* The handler (or the dispatcher, for a stage) reads and submits.  Nothing it read decides anything, except the fence.
Begin(r) ==
    LET q == Reqs[r] IN
    /\ pc[r] = "idle" /\ runs[r] < MaxRuns
    /\ q.t = "pipe" => db.ist[q.i] = "active"            \* the stage is derived after the first metadata read (DESIGN 12, B22)
    /\ pc' = [pc EXCEPT ![r] = "queued"]
    /\ runs' = [runs EXCEPT ![r] = @ + 1]
    /\ snap' = [snap EXCEPT ![r] =
                  [stk |-> IF q.t = "remove" THEN StackOf(db, q.i) ELSE 0,
                   set |-> IF q.t = "create" THEN {i \in Range(q.sel) : StackOf(db, i) # 0} ELSE {},
                   gen |-> IF q.t = "pipe" THEN gen[q.i] ELSE 0]]
    /\ db' = Clean(db)
    /\ step' = [ev |-> "begin", r |-> r]
    /\ UNCHANGED <<out, envn, crashes, gen>>

EvOf(q, o) == CASE o = "created" -> "create"
                [] o = "removed" -> "remove"
                [] o \in {"detected", "applied"} -> "detect"
                [] OTHER -> "refused"

\* One submission is one transaction (DESIGN 6.1).  A schema constraint rolls it back.
Tx(r) ==
    LET q   == Reqs[r]
        d0  == Clean(db)
        res == CASE q.t = "create" -> CreateFx(d0, r)
                 [] q.t = "remove" -> RemoveFx(d0, r)
                 [] q.t = "detect" -> [d |-> DetectFx(d0, q.sc), out |-> "detected"]
                 [] q.t = "pipe"   -> PipeFx(d0, r)
    IN
    /\ pc[r] = "queued"
    /\ db.next <= MaxStacks                               \* bound of the model
    /\ db' = IF res.d.hit THEN d0 ELSE res.d
    /\ out' = [out EXCEPT ![r] = IF res.d.hit THEN "constraint" ELSE res.out]
    /\ step' = [ev |-> IF res.d.hit THEN "refused" ELSE EvOf(q, res.out), r |-> r]
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ runs' = [runs EXCEPT ![r] = IF res.out = "deferred" THEN @ - 1 ELSE @]
    /\ UNCHANGED <<snap, envn, crashes, gen>>

\* The deadline passes while the submission is queued: it never runs (DESIGN 6.1).
Withdraw(r) ==
    /\ pc[r] = "queued"
    /\ pc' = [pc EXCEPT ![r] = "idle"]
    /\ out' = [out EXCEPT ![r] = "withdrawn"]
    /\ db' = Clean(db)
    /\ step' = [ev |-> "withdraw", r |-> r]
    /\ UNCHANGED <<snap, runs, envn, crashes, gen>>

\* restart / timeout: the queued submissions are gone, the catalog is as the last commit left it.
Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ pc' = [r \in RIds |-> "idle"]
    /\ out' = [r \in RIds |-> IF pc[r] = "queued" THEN "lost" ELSE out[r]]
    /\ db' = Clean(db)
    /\ step' = [ev |-> "crash", r |-> 0]
    /\ UNCHANGED <<snap, runs, envn, gen>>

\* The first metadata read of an item settles: it can be a candidate.
MetadataRead(i) ==
    /\ db.ist[i] = "pending"
    /\ db' = [Clean(db) EXCEPT !.ist[i] = "active"]
    /\ step' = [ev |-> "arrive", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, envn, crashes, gen>>

Trash(i) ==
    /\ "trash" \in Env /\ envn < MaxEnv /\ db.ist[i] = "active"
    /\ db' = [Clean(db) EXCEPT !.ist[i] = "trashed"]
    /\ envn' = envn + 1
    /\ step' = [ev |-> "trash", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, crashes, gen>>

Restore(i) ==
    /\ "trash" \in Env /\ envn < MaxEnv /\ db.ist[i] = "trashed"
    /\ db' = [Clean(db) EXCEPT !.ist[i] = "active"]
    /\ envn' = envn + 1
    /\ step' = [ev |-> "restore", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, crashes, gen>>

\* assetstore.Purge calls the stack store in its transaction (DESIGN 6.3, INV-33; purge.go:230-236).
Purge(i) ==
    /\ "purge" \in Env /\ envn < MaxEnv /\ db.ist[i] = "trashed"
    /\ LET st == {StackOf(db, i)} \ {0}
       IN  db' = Bump(NormalizeSet(DeleteItem(Clean(db), i), st), ItemScope[i])   \* G9 the stacks of a purged item are normalized
    /\ envn' = envn + 1
    /\ step' = [ev |-> "purge", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, crashes, gen>>

\* repository-delete: the foreign key cascades (migration:311).
RepoDelete(sc) ==
    /\ "repo" \in Env /\ envn < MaxEnv
    /\ \E i \in Items : ItemScope[i] = sc /\ db.ist[i] # "gone"
    /\ LET d == Clean(db)
       IN  db' = Bump([d EXCEPT
                 !.ist   = [i \in Items |-> IF ItemScope[i] = sc THEN "gone" ELSE d.ist[i]],
                 !.kind  = [s \in Stacks |-> IF d.scope[s] = sc THEN "Absent" ELSE d.kind[s]],
                 !.key   = [s \in Stacks |-> IF d.scope[s] = sc THEN NoKey ELSE d.key[s]],
                 !.mem   = [s \in Stacks |-> IF d.scope[s] = sc THEN <<>> ELSE d.mem[s]],
                 !.cover = [s \in Stacks |-> IF d.scope[s] = sc THEN 0 ELSE d.cover[s]],
                 !.scope = [s \in Stacks |-> IF d.scope[s] = sc THEN NoScope ELSE d.scope[s]]], sc)
    /\ envn' = envn + 1
    /\ step' = [ev |-> "repo-delete", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, crashes, gen>>

\* The asset is reprocessed: its analyze fence moves (asset-pipeline-stage).
Reprocess(i) ==
    /\ "reprocess" \in Env /\ envn < MaxEnv /\ db.ist[i] = "active"
    /\ gen' = [gen EXCEPT ![i] = @ + 1]
    /\ envn' = envn + 1
    /\ db' = Clean(db)
    /\ step' = [ev |-> "reprocess", r |-> 0]
    /\ UNCHANGED <<pc, snap, out, runs, crashes>>

Next ==
    \/ \E r \in RIds : Begin(r) \/ Tx(r) \/ Withdraw(r)
    \/ Crash
    \/ \E i \in Items : MetadataRead(i) \/ Trash(i) \/ Restore(i) \/ Purge(i) \/ Reprocess(i)
    \/ \E sc \in Scopes : RepoDelete(sc)

Spec == Init /\ [][Next]_vars

\* ---------------------------------------------------------------- properties
TypeOK ==
    /\ db.ist \in [Items -> {"pending", "active", "trashed", "gone"}]
    /\ db.kind \in [Stacks -> {"Absent", "manual", "burst"}]
    /\ \A s \in Stacks : /\ db.mem[s] \in Seq(Items)
                         /\ db.cover[s] \in Items \cup {0}
                         /\ db.scope[s] \in Scopes \cup {NoScope}
    /\ db.next \in 1..(MaxStacks + Slack + 1)
    /\ db.bumped \subseteq Scopes
    /\ db.hit = FALSE
    /\ pc \in [RIds -> {"idle", "queued"}]
    /\ runs \in [RIds -> 0..MaxRuns]
    /\ envn \in 0..MaxEnv /\ crashes \in 0..MaxCrash

\* The primary key of asset_stack_members: an item is in at most one stack, once.
OneStackPerItem ==
    \A i \in Items : Cardinality({<<s, j>> \in Stacks \X (1..NItems) : j <= Len(db.mem[s]) /\ db.mem[s][j] = i}) <= 1

\* "the database never holds a degenerate presentation stack" (L:385-392).
MinTwo        == \A s \in Stacks : db.kind[s] # "Absent" => Len(db.mem[s]) >= 2
AbsentIsEmpty == \A s \in Stacks : db.kind[s] = "Absent" => db.mem[s] = <<>> /\ db.key[s] = NoKey
ScopeMatches  == \A s \in Stacks : \A i \in Range(db.mem[s]) : ItemScope[i] = db.scope[s]
CoverIsMember == \A s \in Stacks : db.kind[s] # "Absent" => db.cover[s] \in Range(db.mem[s])
MembersExist  == \A s \in Stacks : \A i \in Range(db.mem[s]) : db.ist[i] \in {"active", "trashed"}
\* The partial unique index on group_key; a manual stack has no key.
BurstKeyUnique ==
    /\ \A s \in Stacks : (db.kind[s] = "burst") = (db.key[s] # NoKey)
    /\ \A s, x \in Stacks : s # x /\ db.kind[s] = "burst" /\ db.kind[x] = "burst" => db.key[s] # db.key[x]
\* E52: every refusal is decided inside the transaction; the schema is never what refuses.
NoConstraintHit == \A r \in RIds : out[r] # "constraint"

View(d) == [ist |-> d.ist, kind |-> d.kind, key |-> d.key, mem |-> d.mem, cover |-> d.cover]

\* "detection is a stateless recompute": a second detection changes nothing.
DetectIsFixedPoint ==
    db.next <= MaxStacks =>
        \A sc \in Scopes : LET d1 == DetectFx(Clean(db), sc)
                           IN  ~d1.hit => View(DetectFx(d1, sc)) = View(d1)

Facts(d, o) == {<<s, d.kind[s], d.mem[s]>> : s \in {x \in Stacks : d.scope[x] = o}}
Quiet == {"begin", "withdraw", "crash", "refused", "arrive", "trash", "restore", "reprocess"}
MergeTargets == {Merges[k].t : k \in 1..Len(Merges)}
MinOf(k) == IF GroupKind[k[1]] = "exif" THEN 2 ELSE 3

\* The table, cell by cell, on what one committed step did to each stack.
Conformance == [][
    LET e == step'.ev IN
    /\ \A s \in Stacks :
        /\ ~(db.kind[s] = "manual" /\ db'.kind[s] = "burst")                    \* E51: stack_kind never changes
        /\ ~(db.kind[s] = "burst" /\ db'.kind[s] = "manual")
        /\ db.kind[s] = "Absent" /\ db'.kind[s] # "Absent" => s >= db.next /\ e \in {"create", "detect"}
    /\ e \in Quiet =>                                                           \* refusals; restart / timeout: -> same state
        \A s \in Stacks : db'.kind[s] = db.kind[s] /\ db'.mem[s] = db.mem[s] /\ db'.cover[s] = db.cover[s]
    /\ e = "create" =>
        /\ \A s \in Stacks : db.kind[s] # "Absent" => db'.kind[s] = db.kind[s] /\ db'.mem[s] = db.mem[s]
        /\ \A s \in Stacks : db.kind[s] = "Absent" /\ db'.kind[s] # "Absent" =>
               /\ db'.kind[s] = "manual"                                        \* Absent x create-manual -> manual
               /\ Range(db'.mem[s]) \subseteq Range(Reqs[step'.r].sel)
               /\ \A i \in Range(Reqs[step'.r].sel) : StackOf(db, i) = 0        \* manual/burst x create-manual: refused
    /\ e = "remove" =>
        \A s \in Stacks :
            /\ db'.kind[s] \in {db.kind[s], "Absent"}                           \* -> same ; -> Absent
            /\ Range(db'.mem[s]) \subseteq Range(db.mem[s])
            /\ s # StackOf(db, Reqs[step'.r].i) => db'.kind[s] = db.kind[s] /\ db'.mem[s] = db.mem[s]
    /\ e = "detect" =>
        \A s \in Stacks :
            /\ db.kind[s] = "Absent" /\ db'.kind[s] # "Absent" =>
                   db'.kind[s] = "burst" /\ Len(db'.mem[s]) >= MinOf(db'.key[s])     \* Absent x detect-burst-new [G2]
            /\ db.kind[s] = "manual" =>                                         \* manual x detect-burst-*: untouched
                   Range(db'.mem[s]) \subseteq Range(db.mem[s]) \cup MergeTargets
            /\ db.kind[s] = "burst" /\ db'.kind[s] = "burst" =>
                   /\ db'.key[s] = db.key[s]
                   /\ LET added == Range(db'.mem[s]) \ Range(db.mem[s])        \* burst x detect-burst-extend: by a whole cluster
                      IN  added # {} /\ GroupKind[db.key[s][1]] = "time" => Cardinality(added) >= 3
    /\ e = "detect" =>                                                          \* structural-merge: unchanged when the pair spans stacks
        \A k \in 1..Len(Merges) :
            LET a == StackOf(db, Merges[k].t)
                b == StackOf(db, Merges[k].s)
            IN  a # 0 /\ b # 0 /\ (Merges[k].live \/ a # b) => db'.ist[Merges[k].s] = db.ist[Merges[k].s]
    /\ e \in {"purge", "repo-delete"} =>
        \A s \in Stacks : db'.kind[s] \in {db.kind[s], "Absent"} /\ Range(db'.mem[s]) \subseteq Range(db.mem[s])
    ]_vars

\* Every change of an owner's stacks advances that owner's event source revision in the same transaction.
Revision == [][\A o \in Scopes : Facts(db, o) # Facts(db', o) => o \in db'.bumped]_vars

\* A stage applies only under its fence.
Fence == [][step'.ev = "detect" /\ step'.r # 0 /\ Reqs[step'.r].t = "pipe" =>
              snap[step'.r].gen = gen[Reqs[step'.r].i] /\ db.ist[Reqs[step'.r].i] = "active"]_vars

\* Amendment 071.  With every metadata read settled and a detection just committed, the burst stacks are what
\* one detection over the same items would make: the same member sets (Sets), the same order and cover (Order).
\* Stated for behaviours without a user's stack request, a trash or a merge.
Wipe(d) == [Clean(d) EXCEPT !.kind = [s \in Stacks |-> "Absent"], !.key = [s \in Stacks |-> NoKey],
                            !.scope = [s \in Stacks |-> NoScope], !.mem = [s \in Stacks |-> <<>>],
                            !.cover = [s \in Stacks |-> 0], !.next = 1]
RECURSIVE DetectEvery(_, _)
DetectEvery(d, S) == IF S = {} THEN d
                     ELSE LET sc == CHOOSE x \in S : TRUE IN DetectEvery(DetectFx(d, sc), S \ {sc})
Canon == DetectEvery(Wipe(db), Scopes)
BurstSets(d)  == {Range(d.mem[s]) : s \in {x \in Stacks : d.kind[x] = "burst"}}
BurstOrder(d) == {<<d.mem[s], d.cover[s]>> : s \in {x \in Stacks : d.kind[x] = "burst"}}
Settled == step.ev = "detect" /\ \A i \in Items : db.ist[i] # "pending"
RecomputeSets  == Settled => BurstSets(db) = BurstSets(Canon)
RecomputeOrder == Settled => BurstOrder(db) = BurstOrder(Canon)

\* ---------------------------------------------------------------- configurations
Sc_A   == [i \in Items |-> "A"]
Sc_AB  == [i \in Items |-> IF i = NItems THEN "B" ELSE "A"]
G_none == [i \in Items |-> 0]
G_all  == [i \in Items |-> 1]
G_two  == [i \in Items |-> IF i <= 3 THEN 1 ELSE 2]
K_exif == <<"exif">>
K_time == <<"time">>
K_both == <<"exif", "time">>
I_all  == Items
I_none == {}
Mg_none == <<>>
Mg_raw  == <<[t |-> 1, s |-> 2, live |-> FALSE]>>
Mg_live == <<[t |-> 1, s |-> 2, live |-> TRUE]>>
E_none == {}
E_trash == {"trash", "purge"}
E_repo  == {"repo"}
E_fence == {"reprocess", "trash"}

Create(q)  == [t |-> "create", sel |-> q]
Remove(i)  == [t |-> "remove", i |-> i]
Detect(sc) == [t |-> "detect", sc |-> sc]
Pipe(i)    == [t |-> "pipe", i |-> i]

R_manual == <<Create(<<1, 2>>), Create(<<2, 3>>), Remove(1), Remove(2)>>
R_three  == <<Create(<<1, 2, 3>>), Remove(1), Remove(2), Create(<<2, 3>>)>>
R_scopes == <<Create(<<1, 2, 3>>), Create(<<3, 1>>), Create(<<3, 2, 1>>), Remove(2)>>
R_detect == <<Detect("A"), Detect("A"), Remove(2), Create(<<1, 2>>)>>
R_time   == <<Detect("A"), Detect("A"), Remove(1), Create(<<1, 2>>)>>
R_env    == <<Detect("A"), Create(<<1, 2>>), Create(<<3, 4>>), Remove(3)>>
R_merge  == <<Detect("A"), Create(<<1, 2>>), Create(<<1, 3>>), Create(<<2, 4>>), Remove(3)>>
R_pipe   == <<Pipe(1), Pipe(2), Detect("A"), Remove(1)>>
R_stages == [i \in Items |-> Pipe(i)]
=============================================================================

------------------------- MODULE RefreshTokenSession -------------------------
(***************************************************************************)
(* The machine `refresh-token-session`                                     *)
(* (migration/design/machines/refresh-token-session.md) and incident I-2.  *)
(*                                                                         *)
(* One user, two browsers (d1, d2), each with a refresh cookie jar.  Rows  *)
(* of `refresh_tokens` are 1..MaxRows; row 1 is d1's session, row 2 d2's;  *)
(* the others are inserted by refresh rotations and logins.  A request is  *)
(* a process: Send (the browser attaches the cookie it holds), Read (the   *)
(* handler's checks before the writer; the old server's read through      *)
(* readQueries), one writer transaction (DESIGN 6.1: load, decide, apply), *)
(* for a login a second transaction (the install's revoke of the previous *)
(* cookie, session.go:51-56), and Respond (the response reaches the       *)
(* browser and its Set-Cookie is applied).  Beside them: RevokeAllForUser, *)
(* UserDisabled, TTLElapses, a client that goes away, a writer deadline,  *)
(* and ServerRestart.                                                      *)
(*                                                                         *)
(* A session (family) is the chain of rows one sign-in starts and refresh *)
(* rotations continue, named by its first row.  `ses` is that fact, a     *)
(* ghost every check reads.  `fam` is the column amendment 131 adds and   *)
(* the logout reads; as written nothing reads it.  In the design the two  *)
(* are equal; mutant M06 makes them differ.                                *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    Setup,        \* "race" | "dup" | "relogin" | "incident": the requests of the run (Plan)
    MaxRevokeAll, \* RevokeAllForUser events (password change, admin reset, MFA or passkey mutation elsewhere)
    MaxDisable,   \* 0 or 1: the admin disables the user (UserDisabled)
    MaxExpire,    \* TTLElapses events
    MaxCrash,     \* ServerRestart events
    Abandons,     \* TRUE: a client may go away while its request waits for the writer
    Timeouts,     \* TRUE: a writer wait may end at its deadline (withdrawn, DESIGN 6.1)
    Amend131,     \* TRUE: logout revokes every unrevoked row of the presented row's session (amendment 131)
    Amend132,     \* TRUE: a logout's writer wait outlives its client (Cleanup, amendment 132)
    TakeE192      \* TRUE: UserDisabled revokes the user's rows (QUESTIONS.md E192 as written); FALSE: the table

ASSUME /\ Setup \in {"race", "dup", "relogin", "incident"}
       /\ MaxRevokeAll \in Nat /\ MaxDisable \in {0, 1} /\ MaxExpire \in Nat /\ MaxCrash \in Nat
       /\ Abandons \in BOOLEAN /\ Timeouts \in BOOLEAN
       /\ Amend131 \in BOOLEAN /\ Amend132 \in BOOLEAN /\ TakeE192 \in BOOLEAN

Devices == {"d1", "d2"}

\* The requests of a run, <<browser, operation>>.  A browser sends them in any
\* order and does not wait for one before the next (I-2: "does not wait").
Plan ==
    CASE Setup = "race"     -> << <<"d1", "refresh">>, <<"d1", "logout">>, <<"d2", "refresh">> >>
      [] Setup = "dup"      -> << <<"d1", "refresh">>, <<"d1", "refresh">>, <<"d1", "logout">> >>
      [] Setup = "relogin"  -> << <<"d1", "logout">>, <<"d1", "login">>, <<"d1", "refresh">> >>
      [] Setup = "incident" -> << <<"d1", "logout">>, <<"d1", "refresh">> >>

Reqs == 1..Len(Plan)
Dv(q)   == Plan[q][1]
Kind(q) == Plan[q][2]
Issuing == {q \in Reqs : Kind(q) \in {"refresh", "login"}}
MaxRows == 2 + Cardinality(Issuing)      \* each issuing request inserts at most one row
Rows    == 1..MaxRows
Cookie  == 0..MaxRows                    \* 0: no cookie
Fams    == Rows
MaxAV   == MaxRevokeAll

RowStates == {"none", "active", "expired", "revoked"}
Results   == {"", "ok", "200", "401", "500", "err", "gone"}
Events    == {"Init", "Send", "Read", "Refresh", "Logout", "Issue", "Replace", "Respond",
              "Abandon", "Timeout", "RevokeAll", "Disable", "TTL", "Restart", "Rest"}
Causes    == {"", "Refresh", "Reuse", "Logout", "Replace", "RevokeAll", "Disable"}

VARIABLES
    st,     \* per row: "none" (not inserted), "active" (is_revoked = 0), "revoked"
    exp,    \* per row: expires_at has passed (derived, never written; TTLElapses)
    fam,    \* per row: the session column the logout reads (amendment 131; unused as written)
    ses,    \* ghost: per row, the session it truly belongs to (what the checks read)
    av,     \* per row: auth_version at issue
    uav,    \* the user's auth_version
    uact,   \* the user's is_active
    nx,     \* the next row id
    jar,    \* per browser: the refresh cookie it holds (0: none)
    pc,     \* per request: "idle", "sent", "read", "issued" (login inserted, install's revoke to come), "done"
    rs,     \* per request: the response was sent (or lost)
    ck,     \* per request: the cookie it carries
    snap,   \* per request: the row as the old read before the writer saw it (service.go:305, :478)
    res,    \* per request: the answer
    nw,     \* per request: the row it issued
    ab,     \* per request: its client went away
    out,    \* ghost: sessions whose logout 2xx was sent
    late,   \* ghost: sessions in which a refresh succeeded after their logout 2xx was sent
    acc,    \* ghost: per session, the auth_version of the last access token issued with it (-1: none)
    rv,     \* ghost: per row, the event that revoked it
    ev,     \* ghost: the event of the last step
    evq,    \* ghost: the request of the last step (0: none)
    nCrash, nRevAll, nDis, nExp

vars == <<st, exp, fam, ses, av, uav, uact, nx, jar, pc, rs, ck, snap, res, nw, ab,
          out, late, acc, rv, ev, evq, nCrash, nRevAll, nDis, nExp>>
envVars == <<nCrash, nRevAll, nDis, nExp>>
reqVars == <<pc, rs, ck, snap, res, nw, ab>>
rowVars == <<st, exp, fam, ses, av, nx, rv, acc>>

\* The table's state of a row.
S(r) == IF st[r] = "none" THEN "none"
        ELSE IF st[r] = "revoked" THEN "revoked"
        ELSE IF exp[r] THEN "expired" ELSE "active"
Now(r) == IF r = 0 THEN "none" ELSE S(r)

FamDead(f) == \A r \in Rows : ses[r] = f => st[r] # "active"
Done(q) == pc[q] = "done" /\ rs[q]

\* One UPDATE ... SET is_revoked = 1 WHERE <rows in R> AND is_revoked = 0.
Revoke(R, why) ==
    /\ st' = [r \in Rows |-> IF r \in R /\ st[r] = "active" THEN "revoked" ELSE st[r]]
    /\ rv' = [r \in Rows |-> IF r \in R /\ st[r] = "active" THEN why ELSE rv[r]]

Init ==
    /\ st = [r \in Rows |-> IF r <= 2 THEN "active" ELSE "none"]
    /\ exp = [r \in Rows |-> FALSE]
    /\ fam = [r \in Rows |-> IF r <= 2 THEN r ELSE 0]
    /\ ses = fam
    /\ av = [r \in Rows |-> 0]
    /\ uav = 0
    /\ uact = TRUE
    /\ nx = 3
    /\ jar = [d \in Devices |-> IF d = "d1" THEN 1 ELSE 2]
    /\ pc = [q \in Reqs |-> "idle"]
    /\ rs = [q \in Reqs |-> FALSE]
    /\ ck = [q \in Reqs |-> 0]
    /\ snap = [q \in Reqs |-> "none"]
    /\ res = [q \in Reqs |-> ""]
    /\ nw = [q \in Reqs |-> 0]
    /\ ab = [q \in Reqs |-> FALSE]
    /\ out = {}
    /\ late = {}
    /\ acc = [f \in Fams |-> IF f <= 2 THEN 0 ELSE -1]
    /\ rv = [r \in Rows |-> ""]
    /\ ev = "Init"
    /\ evq = 0
    /\ nCrash = 0 /\ nRevAll = 0 /\ nDis = 0 /\ nExp = 0

-----------------------------------------------------------------------------
(* Requests *)

\* The browser sends the request with the cookie it holds now.
Send(q) ==
    /\ pc[q] = "idle"
    /\ pc' = [pc EXCEPT ![q] = "sent"]
    /\ ck' = [ck EXCEPT ![q] = jar[Dv(q)]]
    /\ ev' = "Send" /\ evq' = q
    /\ UNCHANGED <<rowVars, uav, uact, jar, rs, snap, res, nw, ab, out, late, envVars>>

\* The handler's checks before the writer: cookie present, CSRF proof, rate
\* limits (tokens.go:89-101, :134-141).  No catalog state changes.  The old
\* server read the row here (service.go:305, :478); `snap` keeps what that read
\* saw.  The design decides inside the transaction (E191) and never uses it.
Read(q) ==
    /\ pc[q] = "sent"
    /\ pc' = [pc EXCEPT ![q] = "read"]
    /\ snap' = [snap EXCEPT ![q] = Now(ck[q])]
    /\ ev' = "Read" /\ evq' = q
    /\ UNCHANGED <<rowVars, uav, uact, jar, rs, ck, res, nw, ab, out, late, envVars>>

\* POST /auth/refresh: one writer transaction (refresh-token-session, column
\* Refresh; service.go:304-377; E191: the rotation is one transaction).
Refresh(q) ==
    LET r == ck[q]
        s == Now(r)                                                          \* G1
        f == ses[r]
        n == nx
    IN
    /\ Kind(q) = "refresh"
    /\ pc[q] = "read"
    /\ pc' = [pc EXCEPT ![q] = "done"]
    /\ ev' = "Refresh" /\ evq' = q
    /\ IF r = 0 THEN                    \* no cookie: auth/session-expired (session.go:103-108)
          /\ res' = [res EXCEPT ![q] = "401"]
          /\ UNCHANGED <<rowVars, nw, late>>
       ELSE IF s = "revoked" THEN       \* reuse: every unrevoked row of the user (service.go:313-333)
          /\ Revoke(Rows, "Reuse")                                           \* RU1
          /\ res' = [res EXCEPT ![q] = "401"]
          /\ UNCHANGED <<exp, fam, ses, av, nx, acc, nw, late>>
       ELSE IF s = "expired" THEN                                            \* X1
          /\ Revoke({r}, "Refresh")
          /\ res' = [res EXCEPT ![q] = "401"]
          /\ UNCHANGED <<exp, fam, ses, av, nx, acc, nw, late>>
       ELSE IF ~uact THEN                                                    \* U1
          /\ Revoke({r}, "Refresh")     \* ErrUserNotFound: the recorded 500 (B7, E195)
          /\ res' = [res EXCEPT ![q] = "500"]
          /\ UNCHANGED <<exp, fam, ses, av, nx, acc, nw, late>>
       ELSE IF av[r] # uav THEN                                              \* V1
          /\ Revoke({r}, "Refresh")
          /\ res' = [res EXCEPT ![q] = "401"]
          /\ UNCHANGED <<exp, fam, ses, av, nx, acc, nw, late>>
       ELSE                             \* rotate: revoke the presented row, then insert (service.go:363-371)
          /\ st' = [st EXCEPT ![r] = "revoked", ![n] = "active"]            \* K1
          /\ rv' = [rv EXCEPT ![r] = IF st[r] = "active" THEN "Refresh" ELSE @]
          /\ fam' = [fam EXCEPT ![n] = fam[r]]                               \* F1
          /\ ses' = [ses EXCEPT ![n] = f]
          /\ av' = [av EXCEPT ![n] = uav]
          /\ nx' = nx + 1
          /\ acc' = [acc EXCEPT ![f] = uav]
          /\ nw' = [nw EXCEPT ![q] = n]
          /\ late' = IF f \in out THEN late \cup {f} ELSE late
          /\ res' = [res EXCEPT ![q] = "ok"]
          /\ UNCHANGED exp
    /\ UNCHANGED <<uav, uact, jar, rs, ck, snap, ab, out, envVars>>

\* POST /auth/logout: one writer transaction (column Logout; service.go:475-484;
\* DESIGN 6.9 "one transaction revokes the session").  Without a cookie it
\* only clears the cookie (tokens.go:134-138).  As written: the presented row
\* if it is unrevoked (GetRefreshTokenByToken filters only is_revoked,
\* users.sql:129-131), else ErrTokenNotFound, ignored (tokens.go:142).
Logout(q) ==
    LET r == ck[q]
        R == IF r = 0 THEN {}
             ELSE IF Amend131 THEN {x \in Rows : fam[x] = fam[r]}           \* S1
             ELSE {r}
    IN
    /\ Kind(q) = "logout"
    /\ pc[q] = "read"
    /\ pc' = [pc EXCEPT ![q] = "done"]
    /\ Revoke(R, "Logout")
    /\ res' = [res EXCEPT ![q] = "200"]
    /\ ev' = "Logout" /\ evq' = q
    /\ UNCHANGED <<exp, fam, ses, av, nx, acc, uav, uact, jar, rs, ck, snap, nw, ab, out, late, envVars>>

\* POST /auth/login (and every other Issue): one transaction inserts a new
\* session (service.go:300, :508-527, :557-581).  A disabled user is refused
\* (the login answers as if the user did not exist, user-account `disabled`).
Login(q) ==
    LET n == nx IN
    /\ Kind(q) = "login"
    /\ pc[q] = "read"
    /\ ev' = "Issue" /\ evq' = q
    /\ IF uact THEN
          /\ st' = [st EXCEPT ![n] = "active"]
          /\ fam' = [fam EXCEPT ![n] = n]
          /\ ses' = [ses EXCEPT ![n] = n]
          /\ av' = [av EXCEPT ![n] = uav]
          /\ nx' = nx + 1
          /\ acc' = [acc EXCEPT ![n] = uav]
          /\ nw' = [nw EXCEPT ![q] = n]
          /\ pc' = [pc EXCEPT ![q] = "issued"]
          /\ res' = [res EXCEPT ![q] = "ok"]
       ELSE
          /\ pc' = [pc EXCEPT ![q] = "done"]
          /\ res' = [res EXCEPT ![q] = "401"]
          /\ UNCHANGED <<st, fam, ses, av, nx, acc, nw>>
    /\ UNCHANGED <<exp, rv, uav, uact, jar, rs, ck, snap, ab, out, late, envVars>>

\* The install's revoke of the cookie the login request carried
\* (ReplacedByNewSession; session.go:51-56): a separate statement.  A revoked
\* row: ErrTokenNotFound, ignored.
Replace(q) ==
    /\ pc[q] = "issued"
    /\ pc' = [pc EXCEPT ![q] = "done"]
    /\ Revoke(IF ck[q] # 0 /\ ck[q] # nw[q] THEN {ck[q]} ELSE {}, "Replace")
    /\ ev' = "Replace" /\ evq' = q
    /\ UNCHANGED <<exp, fam, ses, av, nx, acc, uav, uact, jar, rs, ck, snap, res, nw, ab, out, late, envVars>>

Commit(q) == Refresh(q) \/ Logout(q) \/ Login(q)

\* The response reaches the browser.  Logout: 200 and the cookie cleared
\* (tokens.go:130-145).  Refresh: the new cookie, or session-expired and the
\* cookie cleared (tokens.go:104-110), or the 500 that clears nothing.  A
\* client that went away receives nothing.
Respond(q) ==
    LET d == Dv(q) IN
    /\ ~rs[q]
    /\ pc[q] = "done"                                                        \* R1
    /\ rs' = [rs EXCEPT ![q] = TRUE]
    /\ IF ab[q] \/ res[q] \in {"err", "gone", "500"} THEN UNCHANGED <<jar, out>>
       ELSE IF Kind(q) = "logout" THEN
          /\ jar' = [jar EXCEPT ![d] = 0]
          /\ out' = IF ck[q] = 0 THEN out ELSE out \cup {ses[ck[q]]}
       ELSE IF res[q] = "ok" THEN
          /\ jar' = [jar EXCEPT ![d] = nw[q]]
          /\ UNCHANGED out
       ELSE IF Kind(q) = "refresh" THEN
          /\ jar' = [jar EXCEPT ![d] = 0]
          /\ UNCHANGED out
       ELSE UNCHANGED <<jar, out>>
    /\ ev' = "Respond" /\ evq' = q
    /\ UNCHANGED <<rowVars, uav, uact, pc, ck, snap, res, nw, ab, late, envVars>>

\* The client goes away while the request waits for the writer.  The request's
\* deadline (wait.FromRequest, DESIGN 6.5) carries the cancellation, and a
\* queued submission whose deadline ends is withdrawn (DESIGN 6.1).  With
\* amendment 132 a logout waits on Cleanup instead, as the old
\* catalogtx.CleanupContext did (service.go:474-477).
Abandon(q) ==
    /\ Abandons
    /\ ~ab[q]
    /\ pc[q] \in {"sent", "read"}
    /\ ab' = [ab EXCEPT ![q] = TRUE]
    /\ IF Amend132 /\ Kind(q) = "logout"                                     \* C1
       THEN UNCHANGED <<pc, rs, res>>
       ELSE /\ pc' = [pc EXCEPT ![q] = "done"]
            /\ rs' = [rs EXCEPT ![q] = TRUE]
            /\ res' = [res EXCEPT ![q] = "gone"]
    /\ ev' = "Abandon" /\ evq' = q
    /\ UNCHANGED <<rowVars, uav, uact, jar, ck, snap, nw, out, late, envVars>>

\* The writer wait ends at its deadline: withdrawn, never runs (DESIGN 6.1);
\* the client gets an error and keeps its cookie.
Timeout(q) ==
    /\ Timeouts
    /\ pc[q] \in {"sent", "read"}
    /\ pc' = [pc EXCEPT ![q] = "done"]
    /\ res' = [res EXCEPT ![q] = "err"]
    /\ ev' = "Timeout" /\ evq' = q
    /\ UNCHANGED <<rowVars, uav, uact, jar, rs, ck, snap, nw, ab, out, late, envVars>>

-----------------------------------------------------------------------------
(* Environment *)

\* RevokeAllForUser with its auth_version bump, one transaction
\* (users.sql:140-144; auth/users.go:340, :429; auth/mfa.go:245-251).
RevokeAll ==
    /\ nRevAll < MaxRevokeAll
    /\ nRevAll' = nRevAll + 1
    /\ uav' = uav + 1
    /\ Revoke(Rows, "RevokeAll")
    /\ ev' = "RevokeAll" /\ evq' = 0
    /\ UNCHANGED <<exp, fam, ses, av, nx, acc, uact, jar, reqVars, out, late, nCrash, nDis, nExp>>

\* UserDisabled.  The table: rows untouched, the next refresh revokes
\* (service.go:349-353).  QUESTIONS.md E192 as written: revoked in the same
\* transaction.
Disable ==
    /\ nDis < MaxDisable
    /\ uact
    /\ nDis' = nDis + 1
    /\ uact' = FALSE
    /\ IF TakeE192 THEN Revoke(Rows, "Disable") ELSE UNCHANGED <<st, rv>>
    /\ ev' = "Disable" /\ evq' = 0
    /\ UNCHANGED <<exp, fam, ses, av, nx, acc, uav, jar, reqVars, out, late, nCrash, nRevAll, nExp>>

\* TTLElapses: derived, nothing is written (service.go:336).
Expire(r) ==
    /\ nExp < MaxExpire
    /\ st[r] = "active" /\ ~exp[r]
    /\ nExp' = nExp + 1
    /\ exp' = [exp EXCEPT ![r] = TRUE]
    /\ ev' = "TTL" /\ evq' = 0
    /\ UNCHANGED <<st, fam, ses, av, nx, rv, acc, uav, uact, jar, reqVars, out, late, nCrash, nRevAll, nDis>>

\* ServerRestart: rows persist, nothing reads them at start (service.go:158-168);
\* every request in flight is lost, with its response.
Crash ==
    /\ nCrash < MaxCrash
    /\ nCrash' = nCrash + 1
    /\ pc' = [q \in Reqs |-> IF pc[q] \in {"sent", "read", "issued"} THEN "done" ELSE pc[q]]
    /\ rs' = [q \in Reqs |-> pc[q] # "idle"]
    /\ res' = [q \in Reqs |-> IF pc[q] \in {"sent", "read", "issued"} THEN "gone" ELSE res[q]]
    /\ ev' = "Restart" /\ evq' = 0
    /\ UNCHANGED <<rowVars, uav, uact, jar, ck, snap, nw, ab, out, late, nRevAll, nDis, nExp>>

\* Nothing left to do: the stutter that keeps TLC's deadlock check for real deadlocks.
Rest ==
    /\ \A q \in Reqs : Done(q)
    /\ UNCHANGED vars

Next ==
    \/ \E q \in Reqs : \/ Send(q) \/ Read(q) \/ Commit(q) \/ Replace(q)
                       \/ Respond(q) \/ Abandon(q) \/ Timeout(q)
    \/ RevokeAll
    \/ Disable
    \/ \E r \in Rows : Expire(r)
    \/ Crash
    \/ Rest

Fair == \A q \in Reqs : WF_vars(Read(q)) /\ WF_vars(Commit(q)) /\ WF_vars(Replace(q)) /\ WF_vars(Respond(q))

Spec == Init /\ [][Next]_vars /\ Fair

-----------------------------------------------------------------------------
(* Checks *)

TypeOK ==
    /\ st \in [Rows -> {"none", "active", "revoked"}]
    /\ exp \in [Rows -> BOOLEAN]
    /\ fam \in [Rows -> 0..MaxRows]
    /\ ses \in [Rows -> 0..MaxRows]
    /\ av \in [Rows -> 0..MaxAV]
    /\ uav \in 0..MaxAV /\ uact \in BOOLEAN
    /\ nx \in 3..(MaxRows + 1)
    /\ jar \in [Devices -> Cookie]
    /\ pc \in [Reqs -> {"idle", "sent", "read", "issued", "done"}]
    /\ rs \in [Reqs -> BOOLEAN]
    /\ ck \in [Reqs -> Cookie]
    /\ snap \in [Reqs -> RowStates]
    /\ res \in [Reqs -> Results]
    /\ nw \in [Reqs -> Cookie]
    /\ ab \in [Reqs -> BOOLEAN]
    /\ out \subseteq Fams /\ late \subseteq Fams
    /\ acc \in [Fams -> -1..MaxAV]
    /\ rv \in [Rows -> Causes]
    /\ ev \in Events /\ evq \in 0..Len(Plan)

\* I-2, server side: once a logout's 2xx is sent, no row of the session it
\* presented is unrevoked.  (Stronger than "authenticates": an unrevoked
\* expired row is refused too, and is still counted.)
NoLiveRowAfterLogout == \A f \in out : FamDead(f)

\* I-2 as the incident states it: after the 2xx, every refresh with that
\* session's tokens is refused.
RefusedAfterLogout == late = {}

\* Rotation never leaves two valid tokens of one session (service.go:363-365; E191).
OneLivePerFamily ==
    \A r1, r2 \in Rows : (st[r1] = "active" /\ st[r2] = "active" /\ ses[r1] = ses[r2]) => r1 = r2

\* Every change of a row is a cell of the table, under the event of the step.
Revocations == {<<"active", "revoked">>, <<"expired", "revoked">>}
Cells(e) ==
    CASE e = "Refresh" -> Revocations \cup {<<"none", "active">>}
      [] e \in {"Logout", "Replace", "RevokeAll"} -> Revocations
      [] e = "Disable" -> IF TakeE192 THEN Revocations ELSE {}
      [] e = "Issue" -> {<<"none", "active">>}
      [] e = "TTL" -> {<<"active", "expired">>}
      [] OTHER -> {}

Conformance ==
    [][ /\ \A r \in Rows : S(r)' # S(r) => <<S(r), S(r)'>> \in Cells(ev')
        \* A refresh changes another existing row only by reuse detection.
        /\ ev' = "Refresh" =>
              \A r \in Rows : (S(r)' # S(r) /\ S(r) # "none" /\ r # ck[evq'])
                                 => Now(ck[evq']) = "revoked"
        \* ReplacedByNewSession revokes the presented row only.
        /\ ev' = "Replace" => \A r \in Rows : S(r)' # S(r) => r = ck[evq']
      ]_vars

\* A logout changes only rows of the session it presented (with 131), or only
\* the presented row (as written).  Never another browser's session.
LogoutScoped ==
    [][ ev' = "Logout" =>
          \A x \in Rows : S(x)' # S(x) =>
             IF Amend131 THEN ck[evq'] # 0 /\ ses[x] = ses[ck[evq']] ELSE x = ck[evq']
      ]_vars

\* Fail-closed rotation: a refresh succeeds only from an active row of an
\* eligible user (service.go:336-361), revokes it in the same step, and leaves
\* the new row the only unrevoked row of the session.
RotateOnlyEligible ==
    [][ (ev' = "Refresh" /\ res'[evq'] = "ok") =>
          LET r == ck[evq'] IN
          /\ Now(r) = "active" /\ uact /\ av[r] = uav
          /\ st'[r] = "revoked"
          /\ \A x \in Rows : (ses[x] = ses[r] /\ x # nw'[evq']) => st'[x] # "active"
      ]_vars

\* Reuse detection: a refresh that presents a revoked row leaves no
\* unrevoked row of the user (service.go:313-333).
ReuseRevokesAll ==
    [][ (ev' = "Refresh" /\ ck[evq'] # 0 /\ st[ck[evq']] = "revoked") =>
          \A r \in Rows : st'[r] # "active"
      ]_vars

\* B7, E195 and the recording users-admin-management, step "deactivated
\* user's refresh": a refresh with the unexpired cookie of a disabled user,
\* not revoked since but by the disable itself, answers 500.
RecordedDisabledRefresh ==
    [][ (ev' = "Refresh" /\ ck[evq'] # 0 /\ ~uact /\ ~exp[ck[evq']]
           /\ (st[ck[evq']] = "active" \/ rv[ck[evq']] = "Disable"))
          => res'[evq'] = "500"
      ]_vars

\* Liveness: every request that is sent ends; a logout that presented a
\* session ends that session even if its client goes away (old
\* CleanupContext, service.go:474-477).
EveryRequestEnds == \A q \in Reqs : (pc[q] # "idle") ~> Done(q)
LogoutRevokes ==
    \A q \in Reqs : (Kind(q) = "logout" /\ pc[q] # "idle" /\ ck[q] # 0)
                       ~> (ck[q] # 0 /\ FamDead(ses[ck[q]]))

\* Readings (README, "Readings"): expected to FAIL, and not defects.
\* The strong reading of I-2, access tokens included.  The judge records the
\* access token answering 200 after logout (auth-logout-revokes-session).
AccessEndsAtLogout == \A f \in out : ~(uact /\ acc[f] = uav)
\* A logout of d1 never ends d2's session.  Reuse detection does, when a
\* refresh of d1's own cookie commits after its logout (old server too).
BystanderSurvives == \A r \in Rows : ses[r] = 2 => rv[r] # "Reuse"

=============================================================================

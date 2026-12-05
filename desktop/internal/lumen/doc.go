// Package lumen installs and supervises the optional Lumi node, Lumen
// Intelligence's local inference service. The [Controller] is independent of
// the Server generation: lumid is a separately supervised process tree with
// its own owner lock, while all UI-facing state flows through the Desktop
// snapshot.
//
// The platform archive of the pinned Lumi release ([OfficialReleaseVersion])
// is downloaded, checked against the digest embedded in the Desktop binary,
// and installed into private app data by the [ReleaseInstaller]. The setup
// ([CanonicalSetup]) chooses capabilities, models, the runtime, and a
// model-cache directory; before every start [ApplySetup] runs the installed
// `lumi apply --no-start`, so Lumi alone derives lumid.toml. The node serves
// loopback [DefaultEndpoint], which the Desktop Server profiles name as a
// static node, with LAN discovery off.
//
// The [CurrentFactory] runs lumid under the Desktop supervisor. It refuses to
// start beside a node that already answers on the endpoint, proves the node's
// version and runtime over Lumi's control API before reporting it ready, and
// stops it with control Shutdown and the lumid.token bearer before killing.
// Readiness and model progress come from a WatchStatus subscription, and logs
// from a bounded TailLogs request; model download and warm-up stay
// independent of Server readiness.
package lumen

// Package vec1ext links SQLite Vec1 into the server and registers it on
// every SQLite connection the process opens: the vec1 virtual table, the
// vec1_l2_distance and vec1_cos_distance functions, vec1_train and
// vec1_config.
//
// vec1.c is Vec1 version-0.7 (https://sqlite.org/vec1, public domain; the
// upstream file's SHA-256 is
// 8571bb4f77f9547d11ad11e2f72e0de7d3b2ab44e7930151998bce9377ed4b86) with two
// local changes: the NEON metadata filter uses the signed comparisons the
// arm64 compilers require, and the module's xIntegrity slot is compiled only
// for SQLite 3.44 or newer. On amd64, vec1_scalar.c and vec1_avx2.c build the
// scalar and AVX2/FMA paths and Vec1 picks one at run time; arm64 uses its
// NEON path.
package vec1ext

/*
#cgo CFLAGS: -O3 -DNDEBUG
#cgo linux LDFLAGS: -lm

int sqlite3_vec1_extra_init(const char *);
*/
import "C"

import "sync"

var once sync.Once

// Register makes every SQLite connection opened after it load Vec1. A second
// call does nothing.
func Register() {
	once.Do(func() { C.sqlite3_vec1_extra_init(nil) })
}

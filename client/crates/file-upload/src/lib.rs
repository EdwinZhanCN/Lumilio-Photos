//! Files on this computer on their way to a Server: finding those the user
//! gave ([`find`]), hashing them ([`hash`]) and posting them as a multipart
//! form ([`Upload`]). Files stay on the disk: only a buffer of one is in
//! memory at a time. Every function blocks; a caller with a UI runs them on a
//! thread of its own.
mod files;
mod form;

pub use files::{File, FileError, Hashed, Version, find, hash};
pub use form::{Answer, Error, Form, Part, Upload};

// Minimal EXIF writers for specs that need photographs with known facts:
// they write an APP1 segment into a screenshot JPEG. One big-endian TIFF:
// IFD0 → Exif IFD (DateTimeOriginal) and GPS IFD (version, latitude,
// longitude); `withCameraExif` adds the camera make and model to IFD0 and the
// f-number and ISO to the Exif IFD.
function rational(degrees: number): Buffer {
  const abs = Math.abs(degrees);
  const d = Math.floor(abs);
  const minutes = (abs - d) * 60;
  const m = Math.floor(minutes);
  const s = Math.round((minutes - m) * 60 * 100);
  const out = Buffer.alloc(24);
  [d, 1, m, 1, s, 100].forEach((value, index) => out.writeUInt32BE(value, index * 4));
  return out;
}

export function withExif(jpeg: Buffer, facts: { taken: string; latitude: number; longitude: number }): Buffer {
  if (jpeg[0] !== 0xff || jpeg[1] !== 0xd8) throw new Error("not a JPEG");
  const tiff = Buffer.alloc(190);
  tiff.write("MM", 0, "latin1");
  tiff.writeUInt16BE(42, 2);
  tiff.writeUInt32BE(8, 4);
  const entry = (at: number, tag: number, type: number, count: number, value: number | Buffer) => {
    tiff.writeUInt16BE(tag, at);
    tiff.writeUInt16BE(type, at + 2);
    tiff.writeUInt32BE(count, at + 4);
    if (typeof value === "number") tiff.writeUInt32BE(value, at + 8);
    else value.copy(tiff, at + 8);
  };
  // IFD0 at 8: Exif IFD and GPS IFD pointers.
  tiff.writeUInt16BE(2, 8);
  entry(10, 0x8769, 4, 1, 38);
  entry(22, 0x8825, 4, 1, 76);
  tiff.writeUInt32BE(0, 34);
  // Exif IFD at 38: DateTimeOriginal ("YYYY:MM:DD HH:MM:SS\0") at 56.
  tiff.writeUInt16BE(1, 38);
  entry(40, 0x9003, 2, 20, 56);
  tiff.writeUInt32BE(0, 52);
  tiff.write(`${facts.taken}\0`, 56, "latin1");
  // GPS IFD at 76: version, N/S, latitude (at 142), E/W, longitude (at 166).
  tiff.writeUInt16BE(5, 76);
  entry(78, 0x0000, 1, 4, Buffer.from([2, 3, 0, 0]));
  entry(90, 0x0001, 2, 2, Buffer.from(facts.latitude >= 0 ? "N\0\0\0" : "S\0\0\0", "latin1"));
  entry(102, 0x0002, 5, 3, 142);
  entry(114, 0x0003, 2, 2, Buffer.from(facts.longitude >= 0 ? "E\0\0\0" : "W\0\0\0", "latin1"));
  entry(126, 0x0004, 5, 3, 166);
  tiff.writeUInt32BE(0, 138);
  rational(facts.latitude).copy(tiff, 142);
  rational(facts.longitude).copy(tiff, 166);
  const header = Buffer.from("Exif\0\0", "latin1");
  const length = Buffer.alloc(2);
  length.writeUInt16BE(2 + header.length + tiff.length);
  return Buffer.concat([jpeg.subarray(0, 2), Buffer.from([0xff, 0xe1]), length, header, tiff, jpeg.subarray(2)]);
}

/** `withExif`, plus the camera (make, model) and exposure (f-number, ISO). */
export function withCameraExif(jpeg: Buffer, facts: { taken: string; latitude: number; longitude: number; make: string; model: string; fNumber: number; iso: number }): Buffer {
  if (jpeg[0] !== 0xff || jpeg[1] !== 0xd8) throw new Error("not a JPEG");
  const rational = (degrees: number) => {
    const abs = Math.abs(degrees);
    const d = Math.floor(abs);
    const minutes = (abs - d) * 60;
    const m = Math.floor(minutes);
    const s = Math.round((minutes - m) * 60 * 100);
    const out = Buffer.alloc(24);
    [d, 1, m, 1, s, 100].forEach((value, index) => out.writeUInt32BE(value, index * 4));
    return out;
  };
  const tiff = Buffer.alloc(320);
  tiff.write("MM", 0, "latin1");
  tiff.writeUInt16BE(42, 2);
  tiff.writeUInt32BE(8, 4);
  const entry = (at: number, tag: number, type: number, count: number, value: number | Buffer) => {
    tiff.writeUInt16BE(tag, at);
    tiff.writeUInt16BE(type, at + 2);
    tiff.writeUInt32BE(count, at + 4);
    if (typeof value === "number") tiff.writeUInt32BE(value, at + 8);
    else value.copy(tiff, at + 8);
  };
  let cursor = 170;
  const alloc = (buf: Buffer) => {
    const at = cursor;
    buf.copy(tiff, at);
    cursor += buf.length + (buf.length % 2);
    return at;
  };
  const makeBuf = Buffer.from(`${facts.make}\0`, "latin1");
  const modelBuf = Buffer.from(`${facts.model}\0`, "latin1");
  const makeAt = alloc(makeBuf);
  const modelAt = alloc(modelBuf);
  const fBuf = Buffer.alloc(8);
  fBuf.writeUInt32BE(Math.round(facts.fNumber * 10), 0);
  fBuf.writeUInt32BE(10, 4);
  const fAt = alloc(fBuf);
  const takenBuf = Buffer.from(`${facts.taken}\0`, "latin1");
  const takenAt = alloc(takenBuf);
  const latAt = alloc(rational(facts.latitude));
  const lonAt = alloc(rational(facts.longitude));
  // IFD0 at 8 (4 entries -> 54 bytes -> ends at 62).
  tiff.writeUInt16BE(4, 8);
  entry(10, 0x010f, 2, makeBuf.length, makeAt);
  entry(22, 0x0110, 2, modelBuf.length, modelAt);
  entry(34, 0x8769, 4, 1, 62);
  entry(46, 0x8825, 4, 1, 104);
  tiff.writeUInt32BE(0, 58);
  // Exif IFD at 62 (3 entries -> 42 bytes -> ends at 104).
  tiff.writeUInt16BE(3, 62);
  entry(64, 0x829d, 5, 1, fAt);
  entry(76, 0x8827, 3, 1, Buffer.from([(facts.iso >> 8) & 0xff, facts.iso & 0xff, 0, 0]));
  entry(88, 0x9003, 2, takenBuf.length, takenAt);
  tiff.writeUInt32BE(0, 100);
  // GPS IFD at 104 (5 entries -> 66 bytes -> ends at 170).
  tiff.writeUInt16BE(5, 104);
  entry(106, 0x0000, 1, 4, Buffer.from([2, 3, 0, 0]));
  entry(118, 0x0001, 2, 2, Buffer.from(facts.latitude >= 0 ? "N\0\0\0" : "S\0\0\0", "latin1"));
  entry(130, 0x0002, 5, 3, latAt);
  entry(142, 0x0003, 2, 2, Buffer.from(facts.longitude >= 0 ? "E\0\0\0" : "W\0\0\0", "latin1"));
  entry(154, 0x0004, 5, 3, lonAt);
  tiff.writeUInt32BE(0, 166);
  const header = Buffer.from("Exif\0\0", "latin1");
  const length = Buffer.alloc(2);
  length.writeUInt16BE(2 + header.length + cursor);
  return Buffer.concat([jpeg.subarray(0, 2), Buffer.from([0xff, 0xe1]), length, header, tiff.subarray(0, cursor), jpeg.subarray(2)]);
}

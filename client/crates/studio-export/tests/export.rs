//! The export end to end: files in, files out, read back as pixels.
use image::{DynamicImage, ExtendedColorType, ImageDecoder, ImageEncoder, ImageReader, Rgba, RgbaImage, codecs::jpeg::JpegEncoder, codecs::png::PngEncoder};
use serde_json::{Value, json};
use std::{io::Cursor, path::Path};
use studio_export::{Edit, Face, Format, Logo, Rect, export, sample};

const RED: [u8; 3] = [220, 40, 40];
const GREEN: [u8; 3] = [40, 200, 60];
const BLUE: [u8; 3] = [40, 60, 220];
const GREY: [u8; 3] = [128, 128, 128];

fn png(image: &RgbaImage) -> Vec<u8> {
    let mut file = vec![];
    PngEncoder::new(&mut file).write_image(image, image.width(), image.height(), ExtendedColorType::Rgba8).unwrap();
    file
}

fn plain(width: u32, height: u32, [r, g, b]: [u8; 3]) -> Vec<u8> {
    png(&RgbaImage::from_pixel(width, height, Rgba([r, g, b, 255])))
}

/// Red top left, green top right, blue bottom left, grey bottom right.
fn quarters(width: u32, height: u32) -> RgbaImage {
    RgbaImage::from_fn(width, height, |x, y| {
        let [r, g, b] = [[RED, GREEN], [BLUE, GREY]][usize::from(y >= height / 2)][usize::from(x >= width / 2)];
        Rgba([r, g, b, 255])
    })
}

fn edit(value: Value) -> Edit {
    serde_json::from_value(value).unwrap()
}

fn to_png(source: &[u8], value: Value) -> RgbaImage {
    to_png_with(source, value, &[], &[])
}

fn to_png_with(source: &[u8], value: Value, faces: &[Face], logos: &[Logo]) -> RgbaImage {
    image::load_from_memory(&export(source, &edit(value), faces, logos, Format::Png, 1.0).unwrap()).unwrap().into_rgba8()
}

#[track_caller]
fn near(image: &RgbaImage, x: u32, y: u32, [r, g, b]: [u8; 3], within: u8) {
    let Rgba(found) = image.get_pixel(x, y);
    assert!(found.iter().zip([r, g, b, 255]).all(|(a, b)| a.abs_diff(b) <= within), "at {x},{y}: {found:?}, not {:?}", [r, g, b]);
}

fn face(package: &str, file: &str, family: &str, weight: u16) -> Face {
    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("../../node_modules/@fontsource").join(package).join("files").join(file);
    let file = std::fs::read(&path).unwrap_or_else(|error| panic!("{}: {error} (task client:install)", path.display()));
    Face::new(family.into(), weight, false, file).unwrap()
}

fn faces() -> Vec<Face> {
    vec![
        face("inter", "inter-latin-400-normal.woff2", "Inter", 400),
        face("inter", "inter-latin-700-normal.woff2", "Inter", 700),
        face("noto-sans-sc", "noto-sans-sc-chinese-simplified-400-normal.woff2", "Noto Sans SC", 400),
    ]
}

/// The box around the pixels `is` accepts: left, top, right, bottom.
fn extent(image: &RgbaImage, is: impl Fn([u8; 4]) -> bool) -> Option<[u32; 4]> {
    image.enumerate_pixels().filter(|(_, _, pixel)| is(pixel.0)).fold(None, |found, (x, y, _)| {
        let [l, t, r, b] = found.unwrap_or([x, y, x, y]);
        Some([l.min(x), t.min(y), r.max(x), b.max(y)])
    })
}

fn white(pixel: [u8; 4]) -> bool {
    pixel[..3].iter().all(|c| *c > 200)
}

#[test]
fn cuts_then_scales_then_flips_then_turns() {
    let photo = png(&quarters(80, 40));
    let same = to_png(&photo, json!({}));
    assert_eq!(same, quarters(80, 40), "no edit changes no pixel");

    // A quarter turn clockwise brings the bottom left to the top left.
    let turned = to_png(&photo, json!({ "rotation": 90 }));
    assert_eq!(turned.dimensions(), (40, 80));
    near(&turned, 5, 5, BLUE, 0);
    near(&turned, 35, 5, RED, 0);
    // Flipped first: green is top left, then turns to the top right.
    let flipped = to_png(&photo, json!({ "rotation": 90, "flipHorizontal": true }));
    near(&flipped, 35, 5, GREEN, 0);
    near(&flipped, 5, 5, GREY, 0);
    let back = to_png(&photo, json!({ "rotation": -90, "flipVertical": true }));
    near(&back, 5, 5, GREY, 0);

    // The right half, its long edge brought from 40 to 20.
    let cropped = to_png(&photo, json!({ "crop": { "x": 40, "y": 0, "width": 40, "height": 30 }, "maxEdge": 20 }));
    assert_eq!(cropped.dimensions(), (20, 15));
    near(&cropped, 3, 3, GREEN, 1);
    near(&cropped, 3, 13, GREY, 1);
    // A crop past the photo keeps what there is; no size enlarges it.
    assert_eq!(to_png(&photo, json!({ "crop": { "x": 60, "y": 30, "width": 90, "height": 90 }, "maxEdge": 4000 })).dimensions(), (20, 10));
    assert!(export(&photo, &edit(json!({ "rotation": 45 })), &[], &[], Format::Png, 1.0).is_err());
    assert!(export(b"not a photo", &Edit::default(), &[], &[], Format::Png, 1.0).is_err());
}

#[test]
fn develops_with_every_slider_the_app_sends() {
    let photo = plain(8, 8, GREY);
    let neutral = json!({ "exposure": 0, "contrast": 0, "highlights": 0, "shadows": 0, "whites": 0, "blacks": 0, "temperature": 0, "tint": 0, "vibrance": 0, "saturation": 0, "clarity": 0, "sharpness": 0, "noiseReduction": 0 });
    near(&to_png(&photo, json!({ "adjustments": neutral })), 4, 4, GREY, 0);
    // One stop doubles the light: 128 is 0.216 linear, 0.432 is 175.
    near(&to_png(&photo, json!({ "adjustments": { "exposure": 1 } })), 4, 4, [175; 3], 1);
    // Every other key reaches the develop too.
    let noisy = png(&RgbaImage::from_fn(9, 9, |x, y| Rgba([(x * 28) as u8, (y * 20 + 5) as u8, 90, 255])));
    let before = to_png(&noisy, json!({}));
    for key in neutral.as_object().unwrap().keys() {
        assert_ne!(to_png(&noisy, json!({ "adjustments": { key: 60 } })), before, "{key}");
    }
}

/// A little- or big-endian EXIF with an orientation, dimensions, a make and a
/// thumbnail IFD.
fn exif(little: bool, orientation: u16) -> Vec<u8> {
    let u16 = |v: u16| if little { v.to_le_bytes() } else { v.to_be_bytes() };
    let u32 = |v: u32| if little { v.to_le_bytes() } else { v.to_be_bytes() };
    let short = |v: u16| [u16(v), [0, 0]].concat();
    let entry = |tag: u16, kind: u16, count: u32, value: Vec<u8>| [u16(tag).to_vec(), u16(kind).to_vec(), u32(count).to_vec(), value].concat();
    let exif_ifd = 8 + 2 + 3 * 12 + 4;
    let thumbnail_ifd = exif_ifd + 2 + 2 * 12 + 4;
    [
        if little { b"II".to_vec() } else { b"MM".to_vec() },
        u16(42).to_vec(),
        u32(8).to_vec(),
        u16(3).to_vec(),
        entry(0x010f, 2, 4, b"Cam\0".to_vec()),
        entry(0x0112, 3, 1, short(orientation)),
        entry(0x8769, 4, 1, u32(exif_ifd).to_vec()),
        u32(thumbnail_ifd).to_vec(),
        u16(2).to_vec(),
        entry(0xa002, 4, 1, u32(9999).to_vec()),
        entry(0xa003, 3, 1, short(8888)),
        u32(0).to_vec(),
        u16(0).to_vec(),
        u32(0).to_vec(),
    ]
    .concat()
}

fn jpeg_with(exif: Vec<u8>, image: &RgbaImage) -> Vec<u8> {
    let mut file = vec![];
    let mut encoder = JpegEncoder::new_with_quality(&mut file, 95);
    encoder.set_exif_metadata(exif).unwrap();
    encoder.write_image(&DynamicImage::from(image.clone()).into_rgb8(), image.width(), image.height(), ExtendedColorType::Rgb8).unwrap();
    file
}

#[test]
fn turns_by_the_exif_and_carries_it_corrected() {
    for little in [true, false] {
        // Orientation 6: shown a quarter turn clockwise.
        let photo = jpeg_with(exif(little, 6), &quarters(80, 48));
        for format in [Format::Jpeg, Format::Webp] {
            let file = export(&photo, &Edit::default(), &[], &[], format, 0.95).unwrap();
            let mut decoder = ImageReader::new(Cursor::new(&file)).with_guessed_format().unwrap().into_decoder().unwrap();
            let carried = decoder.exif_metadata().unwrap().expect("the original's EXIF");
            let mut expected = exif(little, 1);
            // The thumbnail's offset goes, the export's size comes.
            expected[46..50].fill(0);
            let (width, height) = (48u32, 80u16);
            expected[60..64].copy_from_slice(&if little { width.to_le_bytes() } else { width.to_be_bytes() });
            expected[72..74].copy_from_slice(&if little { height.to_le_bytes() } else { height.to_be_bytes() });
            assert_eq!(carried, expected, "{format:?}");
            let image = DynamicImage::from_decoder(decoder).unwrap().into_rgba8();
            assert_eq!(image.dimensions(), (48, 80));
            near(&image, 8, 8, BLUE, 12);
            near(&image, 40, 8, RED, 12);
        }
        let png = export(&photo, &Edit::default(), &[], &[], Format::Png, 1.0).unwrap();
        let mut decoder = ImageReader::new(Cursor::new(&png)).with_guessed_format().unwrap().into_decoder().unwrap();
        assert_eq!(decoder.exif_metadata().unwrap(), None);
    }
    // EXIF that cannot be read is left behind, not the export.
    let photo = jpeg_with(b"II*\0\xff\xff\xff\xff".to_vec(), &quarters(16, 16));
    assert!(export(&photo, &Edit::default(), &[], &[], Format::Jpeg, 0.9).is_ok());
}

/// As the Server's PNG of a HEIC of more than 8 bits is.
#[test]
fn reads_a_deep_png_with_its_exif() {
    let photo = DynamicImage::from(quarters(80, 48)).into_rgb16();
    let bytes: Vec<u8> = photo.as_raw().iter().flat_map(|sample| sample.to_ne_bytes()).collect();
    let mut file = vec![];
    let mut encoder = PngEncoder::new(&mut file);
    encoder.set_exif_metadata(exif(true, 1)).unwrap();
    encoder.write_image(&bytes, 80, 48, ExtendedColorType::Rgb16).unwrap();
    let export = export(&file, &Edit::default(), &[], &[], Format::Jpeg, 0.95).unwrap();
    let mut decoder = ImageReader::new(Cursor::new(&export)).with_guessed_format().unwrap().into_decoder().unwrap();
    assert!(decoder.exif_metadata().unwrap().expect("the original's EXIF").windows(3).any(|make| make == b"Cam"));
    let image = DynamicImage::from_decoder(decoder).unwrap().into_rgba8();
    near(&image, 8, 8, RED, 12);
    near(&image, 72, 40, GREY, 12);
}

#[test]
fn converts_a_wide_gamut_photo_to_srgb() {
    let mut photo = vec![];
    let mut encoder = PngEncoder::new(&mut photo);
    encoder.set_icc_profile(moxcms::ColorProfile::new_display_p3().encode().unwrap()).unwrap();
    encoder.write_image(&[200, 100, 100, 255].repeat(16), 4, 4, ExtendedColorType::Rgba8).unwrap();
    // By the two spaces' matrices, Display P3's (200, 100, 100) in sRGB.
    near(&to_png(&photo, json!({})), 1, 1, [215, 93, 97], 1);
}

fn canvas(value: Value) -> Value {
    let mut canvas = json!({ "pad": { "top": 0, "right": 0, "bottom": 0, "left": 0 }, "background": { "kind": "solid", "color": "#ffffff" }, "outerRadius": 0, "innerRadius": 0, "scrim": null, "vignette": 0 });
    canvas.as_object_mut().unwrap().extend(value.as_object().unwrap().clone());
    json!({ "canvas": canvas })
}

#[test]
fn frames_the_photo() {
    let photo = plain(200, 100, RED);
    // Room of the short edge (100), more under the photo.
    let pad = json!({ "top": 0.1, "right": 0.1, "bottom": 0.4, "left": 0.1 });
    let framed = to_png(&photo, canvas(json!({ "pad": pad, "innerRadius": 0.2, "outerRadius": 0.1 })));
    assert_eq!(framed.dimensions(), (220, 150));
    near(&framed, 110, 60, RED, 0);
    near(&framed, 5, 75, [255; 3], 0);
    near(&framed, 110, 130, [255; 3], 0);
    near(&framed, 11, 11, [255; 3], 0);
    assert_eq!(framed.get_pixel(0, 0).0[3], 0, "the output's corner is cut");

    let gradient = to_png(&photo, canvas(json!({ "pad": pad, "background": { "kind": "gradient", "from": "#000000", "to": "#ffffff", "angle": 90 } })));
    let grey = |y| gradient.get_pixel(5, y).0[0];
    assert!(grey(0) < 60 && grey(149) > 195 && grey(40) < grey(100), "{} {} {} {}", grey(0), grey(40), grey(100), grey(149));

    let scrim = json!({ "edge": "bottom", "from": "rgba(0,0,0,0)", "to": "rgba(0, 0, 0, 0.5)", "height": 0.5 });
    let washed = to_png(&photo, canvas(json!({ "scrim": scrim })));
    near(&washed, 100, 45, RED, 0);
    near(&washed, 100, 99, RED.map(|c| c / 2), 3);

    let vignette = to_png(&plain(200, 100, [200; 3]), canvas(json!({ "vignette": 0.5 })));
    near(&vignette, 100, 50, [200; 3], 1);
    near(&vignette, 0, 0, [100; 3], 3);
}

#[test]
fn frosts_the_photo_behind_itself() {
    let pad = json!({ "top": 0.2, "right": 0.2, "bottom": 0.2, "left": 0.2 });
    let frosted = |brightness: f32| canvas(json!({ "pad": pad, "background": { "kind": "frosted", "blur": 0.06, "brightness": brightness, "overscan": 1.12 } }));
    // Black left, white right: the frost keeps them, the edge between blurred.
    let halves = png(&RgbaImage::from_fn(400, 200, |x, _| if x < 200 { Rgba([0, 0, 0, 255]) } else { Rgba([255; 4]) }));
    let image = to_png(&halves, frosted(-0.16));
    assert_eq!(image.dimensions(), (480, 280));
    let at = |x| image.get_pixel(x, 10).0[0];
    assert!(at(5) < 3 && at(475).abs_diff(214) < 3, "{} {}", at(5), at(475));
    assert!(at(240).abs_diff(107) < 12, "the middle is half way: {}", at(240));
    assert!((200..280).map(at).is_sorted());
    // Lighter adds light.
    near(&to_png(&halves, frosted(0.2)), 5, 10, [51; 3], 2);
    // No blur is still the photo, larger.
    let sharp = canvas(json!({ "pad": pad, "background": { "kind": "frosted", "blur": 0, "brightness": 0, "overscan": 1 } }));
    near(&to_png(&plain(40, 20, GREEN), sharp), 2, 2, GREEN, 1);
}

fn text(value: Value) -> Value {
    let mut layer = json!({
        "id": "t", "type": "text", "text": "HHHH", "x": 0.5, "y": 0.5, "rotation": 0, "opacity": 1, "shadow": null, "zPosition": 1, "fromTemplate": false,
        "font": { "family": "Inter", "weight": 700, "italic": false, "size": 0.1, "tracking": 0, "lineHeight": 1.2 },
        "textCase": "none", "align": "center", "fill": { "kind": "solid", "color": "#ffffff", "opacity": 1 }, "stroke": null, "background": null, "underline": false, "strikethrough": false
    });
    layer.as_object_mut().unwrap().extend(value.as_object().unwrap().clone());
    json!({ "layers": [layer] })
}

#[test]
fn draws_text_where_the_layer_says() {
    let photo = plain(600, 300, [20; 3]);
    let faces = faces();
    let draw = |value: Value| to_png_with(&photo, text(value), &faces, &[]);
    let glyphs = |value: Value| extent(&draw(value), white).expect("text");

    // Inter Bold's H is 1522 units of 2048 wide and 1490 tall, at 60 px.
    let [left, top, right, bottom] = glyphs(json!({}));
    assert!((left + right + 1).abs_diff(600) <= 2, "centred: {left} to {right}");
    assert!((bottom - top + 1).abs_diff(44) <= 1, "{top} to {bottom}");
    assert!(((170..176).contains(&(right - left + 1))), "{left} to {right}");
    let middle = (top + bottom) as i32 / 2;
    assert!((middle - 150).abs() <= 4, "capitals sit about the middle: {middle}");

    // Tracking spreads the letters, its last space pushing them left.
    let spread = glyphs(json!({ "font": { "family": "Inter", "weight": 700, "italic": false, "size": 0.1, "tracking": 0.5, "lineHeight": 1.2 } }));
    assert_eq!((spread[2] - spread[0]).abs_diff(right - left + 90), 0);
    assert!(300 - spread[0] > spread[2] - 300 + 25);

    // Two lines, one line height (72 px) apart, the short one at the left.
    let lines = |align: &str| draw(json!({ "text": "HHHH\nI", "align": align }));
    let short = |image: &RgbaImage| {
        let lower = image::imageops::crop_imm(image, 0, 152, 600, 148).to_image();
        extent(&lower, white).unwrap()
    };
    assert!(short(&lines("left"))[0].abs_diff(left) <= 2);
    assert!(short(&lines("right"))[2].abs_diff(right) <= 2);
    assert_eq!(short(&lines("center"))[1] + 152 - glyphs(json!({ "text": "HHHH\nI" }))[1], 72);

    // A quarter turn, a lower case raised, half opaque.
    let turned = glyphs(json!({ "rotation": 90 }));
    assert!((turned[3] - turned[1]).abs_diff(right - left) <= 1);
    assert_eq!(draw(json!({ "text": "hhhh", "textCase": "upper" })), draw(json!({})));
    let half = draw(json!({ "text": "I", "opacity": 0.5, "font": { "family": "Inter", "weight": 700, "size": 0.5, "lineHeight": 1 } }));
    near(&half, 300, 150, [138; 3], 1);
}

#[test]
fn outlines_shadows_and_backs_text() {
    let photo = plain(600, 300, [20; 3]);
    let faces = faces();
    let draw = |value: Value| to_png_with(&photo, text(value), &faces, &[]);
    let is = |color: [u8; 3]| move |pixel: [u8; 4]| pixel[..3].iter().zip(color).all(|(a, b)| a.abs_diff(b) < 30);

    let [left, top, right, bottom] = extent(&draw(json!({})), white).unwrap();
    // The outline adds its width (6 px) all round.
    let outlined = extent(&draw(json!({ "stroke": { "color": "#28c83c", "width": 0.01 } })), is(GREEN)).unwrap();
    for (outer, inner) in [(outlined[0], left), (outlined[1], top), (right, outlined[2]), (bottom, outlined[3])] {
        assert!((inner as i32 - outer as i32 - 6).abs() <= 1, "{outlined:?} around {:?}", [left, top, right, bottom]);
    }
    // A sharp shadow 30 px right and down is the shape again.
    let shadow = json!({ "color": "#dc2828", "opacity": 1, "blur": 0, "offsetX": 0.05, "offsetY": 0.1 });
    let cast = extent(&draw(json!({ "shadow": shadow })), is(RED)).unwrap();
    assert!(cast[2].abs_diff(right + 30) <= 1 && cast[3].abs_diff(bottom + 60) <= 1, "{cast:?}");
    // A block behind it: the lines' box and its padding, of the font size.
    let background = json!({ "fill": { "kind": "solid", "color": "#dc2828", "opacity": 1 }, "padding": { "top": 0.5, "right": 0, "bottom": 0, "left": 0 } });
    let block = extent(&draw(json!({ "background": background })), is(RED)).unwrap();
    assert_eq!((block[1], block[3]), (150 - 36 - 30, 150 + 36 - 1));
}

#[test]
fn draws_every_character_in_a_bundled_face() {
    let photo = plain(600, 300, [20; 3]);
    let width = |text_: &str, family: &str| {
        let font = json!({ "family": family, "weight": 400, "size": 0.1, "lineHeight": 1.2 });
        let [l, _, r, _] = extent(&to_png_with(&photo, text(json!({ "text": text_, "font": font })), &faces(), &[]), white).unwrap();
        r - l
    };
    // Four Han characters, a font size (60 px) each, whichever family is asked.
    assert!(width("流明摄影", "Noto Sans SC").abs_diff(236) < 8);
    assert!(width("流明摄影", "Inter").abs_diff(236) < 8);
    // Latin beside them keeps its shape and its place.
    assert!(width("流明 HHHH", "Noto Sans SC") > 120 + 130);
    assert!(export(&photo, &edit(text(json!({}))), &[], &[], Format::Png, 1.0).is_err(), "no face at all");
}

#[test]
fn places_and_tints_a_brand_mark() {
    let photo = plain(400, 200, [20; 3]);
    let svg = r##"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20"><rect width="20" height="20" fill="#dc2828"/><rect x="20" width="20" height="20" fill="#28c83c"/></svg>"##;
    let logo = |key: &str, color: Value| serde_json::from_value::<Logo>(json!({ "key": key, "brand": "b", "variant": "v", "svg": svg, "aspect": 2, "color": color })).unwrap();
    let logos = [logo("b:v:original", Value::Null), logo("b:v:#ffffff", json!("#ffffff"))];
    let layer = |color: Value| json!({ "layers": [{ "id": "l", "type": "logo", "brand": "b", "variant": "v", "color": color, "size": 0.2, "x": 0.25, "y": 0.5, "rotation": 0, "opacity": 1, "shadow": null, "zPosition": 1, "fromTemplate": false }] });
    let own = to_png_with(&photo, layer(Value::Null), &[], &logos);
    near(&own, 70, 100, RED, 0);
    near(&own, 130, 100, GREEN, 0);
    let tinted = to_png_with(&photo, layer(json!("#ffffff")), &[], &logos);
    assert_eq!(extent(&tinted, white), Some([60, 80, 139, 119]));
    // A mark the app sent no drawing for is left out.
    assert_eq!(to_png_with(&photo, layer(json!("#000000")), &[], &logos), to_png(&photo, json!({})));
}

#[test]
fn samples_how_bright_the_photo_is() {
    let photo = png(&RgbaImage::from_fn(100, 100, |x, _| if x < 50 { Rgba([0, 0, 0, 255]) } else { Rgba([255; 4]) }));
    let region = |x: f64, width: f64| Rect { x, y: 0.0, width, height: 1.0 };
    let regions = [region(0.0, 0.4), region(0.6, 0.4), region(0.0, 1.0), region(2.0, 1.0)];
    let levels = sample(&photo, &Edit::default(), &regions).unwrap();
    for (level, expected) in levels.iter().zip([0.0, 1.0, 0.5, 0.3]) {
        assert!((level - expected).abs() < 0.02, "{levels:?}");
    }
    // The crop is a fraction here: the white half alone.
    let cropped = edit(json!({ "crop": { "x": 0.5, "y": 0, "width": 0.5, "height": 1 }, "maxEdge": 960 }));
    assert!(sample(&photo, &cropped, &[region(0.0, 0.4)]).unwrap()[0] > 0.99);
}

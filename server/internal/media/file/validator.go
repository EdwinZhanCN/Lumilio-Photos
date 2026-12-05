package file

import (
	"fmt"
	"path/filepath"
	"server/internal/media/assetmeta"
	"strings"
)

// SupportedFormats contains all file formats supported by the backend
type SupportedFormats struct {
	Photos map[string]bool
	Videos map[string]bool
	Audios map[string]bool
	RAW    map[string]bool
}

var (
	// Supported photo/image extensions
	supportedPhotoExts = map[string]bool{
		".jpg":  true,
		".jpeg": true,
		".png":  true,
		".webp": true,
		".gif":  true,
		".bmp":  true,
		".tiff": true,
		".tif":  true,
		".heic": true,
		".heif": true,
		".avif": true,
		".jxl":  true,
	}

	// Supported RAW photo extensions
	supportedRAWExts = map[string]bool{
		".cr2": true, // Canon
		".cr3": true, // Canon
		".nef": true, // Nikon
		".arw": true, // Sony
		".dng": true, // Adobe Digital Negative
		".orf": true, // Olympus
		".rw2": true, // Panasonic
		".pef": true, // Pentax
		".raf": true, // Fujifilm
		".mrw": true, // Minolta/Konica Minolta
		".srw": true, // Samsung
		".rwl": true, // Leica
		".x3f": true, // Sigma
	}

	// Supported video extensions
	supportedVideoExts = map[string]bool{
		".mp4":  true,
		".mov":  true,
		".avi":  true,
		".mkv":  true,
		".webm": true,
		".flv":  true,
		".wmv":  true,
		".m4v":  true,
		".3gp":  true,
		".mpg":  true,
		".mpeg": true,
		".m2ts": true,
		".mts":  true,
		".ogv":  true,
	}

	// Supported audio extensions
	supportedAudioExts = map[string]bool{
		".mp3":  true,
		".aac":  true,
		".m4a":  true,
		".flac": true,
		".wav":  true,
		".ogg":  true,
		".aiff": true,
		".wma":  true,
		".opus": true,
		".oga":  true,
	}

	// MIME type to asset type mapping
	mimeTypeToAssetType = map[string]assetmeta.AssetType{
		// Images
		"image/jpeg":        assetmeta.AssetTypePhoto,
		"image/jpg":         assetmeta.AssetTypePhoto,
		"image/png":         assetmeta.AssetTypePhoto,
		"image/webp":        assetmeta.AssetTypePhoto,
		"image/gif":         assetmeta.AssetTypePhoto,
		"image/bmp":         assetmeta.AssetTypePhoto,
		"image/tiff":        assetmeta.AssetTypePhoto,
		"image/heic":        assetmeta.AssetTypePhoto,
		"image/heif":        assetmeta.AssetTypePhoto,
		"image/avif":        assetmeta.AssetTypePhoto,
		"image/jxl":         assetmeta.AssetTypePhoto,
		"image/x-canon-cr2": assetmeta.AssetTypePhoto,
		"image/x-canon-cr3": assetmeta.AssetTypePhoto,
		"image/x-nikon-nef": assetmeta.AssetTypePhoto,
		"image/x-sony-arw":  assetmeta.AssetTypePhoto,
		"image/x-adobe-dng": assetmeta.AssetTypePhoto,

		// Videos
		"video/mp4":        assetmeta.AssetTypeVideo,
		"video/quicktime":  assetmeta.AssetTypeVideo,
		"video/x-msvideo":  assetmeta.AssetTypeVideo,
		"video/x-matroska": assetmeta.AssetTypeVideo,
		"video/webm":       assetmeta.AssetTypeVideo,
		"video/x-flv":      assetmeta.AssetTypeVideo,
		"video/x-ms-wmv":   assetmeta.AssetTypeVideo,
		"video/mpeg":       assetmeta.AssetTypeVideo,
		"video/3gpp":       assetmeta.AssetTypeVideo,
		"video/ogg":        assetmeta.AssetTypeVideo,

		// Audio
		"audio/mpeg":     assetmeta.AssetTypeAudio,
		"audio/mp3":      assetmeta.AssetTypeAudio,
		"audio/aac":      assetmeta.AssetTypeAudio,
		"audio/mp4":      assetmeta.AssetTypeAudio,
		"audio/x-m4a":    assetmeta.AssetTypeAudio,
		"audio/flac":     assetmeta.AssetTypeAudio,
		"audio/wav":      assetmeta.AssetTypeAudio,
		"audio/x-wav":    assetmeta.AssetTypeAudio,
		"audio/ogg":      assetmeta.AssetTypeAudio,
		"audio/x-aiff":   assetmeta.AssetTypeAudio,
		"audio/x-ms-wma": assetmeta.AssetTypeAudio,
		"audio/opus":     assetmeta.AssetTypeAudio,
	}

	canonicalMimeByExtension = map[string]string{
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".png":  "image/png",
		".webp": "image/webp",
		".gif":  "image/gif",
		".bmp":  "image/bmp",
		".tiff": "image/tiff",
		".tif":  "image/tiff",
		".heic": "image/heic",
		".heif": "image/heif",
		".avif": "image/avif",
		".jxl":  "image/jxl",
		".cr2":  "image/x-canon-cr2",
		".cr3":  "image/x-canon-cr3",
		".nef":  "image/x-nikon-nef",
		".arw":  "image/x-sony-arw",
		".dng":  "image/x-adobe-dng",
		".orf":  "image/x-olympus-orf",
		".rw2":  "image/x-panasonic-rw2",
		".pef":  "image/x-pentax-pef",
		".raf":  "image/x-fuji-raf",
		".mrw":  "image/x-minolta-mrw",
		".srw":  "image/x-samsung-srw",
		".rwl":  "image/x-leica-rwl",
		".x3f":  "image/x-sigma-x3f",
		".mp4":  "video/mp4",
		".mov":  "video/quicktime",
		".avi":  "video/x-msvideo",
		".mkv":  "video/x-matroska",
		".webm": "video/webm",
		".flv":  "video/x-flv",
		".wmv":  "video/x-ms-wmv",
		".m4v":  "video/mp4",
		".3gp":  "video/3gpp",
		".mpg":  "video/mpeg",
		".mpeg": "video/mpeg",
		".m2ts": "video/mp2t",
		".mts":  "video/mp2t",
		".ogv":  "video/ogg",
		".mp3":  "audio/mpeg",
		".aac":  "audio/aac",
		".m4a":  "audio/mp4",
		".flac": "audio/flac",
		".wav":  "audio/wav",
		".ogg":  "audio/ogg",
		".aiff": "audio/x-aiff",
		".wma":  "audio/x-ms-wma",
		".opus": "audio/opus",
		".oga":  "audio/ogg",
	}

	rawFormatByExtension = map[string]string{
		".cr2": "CR2",
		".cr3": "CR3",
		".nef": "NEF",
		".arw": "ARW",
		".dng": "DNG",
		".orf": "ORF",
		".rw2": "RW2",
		".pef": "PEF",
		".raf": "RAF",
		".mrw": "MRW",
		".srw": "SRW",
		".rwl": "RWL",
		".x3f": "X3F",
	}
)

// Validator handles file validation logic
type Validator struct{}

// NewValidator creates a new file validator
func NewValidator() *Validator {
	return &Validator{}
}

// MediaInfo is the canonical media description derived from the filename.
type MediaInfo struct {
	AssetType assetmeta.AssetType
	Extension string
	MimeType  string
	IsRAW     bool
	RawFormat string
}

// ValidationResult contains the result of file validation
type ValidationResult struct {
	Valid       bool
	AssetType   assetmeta.AssetType
	Extension   string
	MimeType    string
	IsRAW       bool
	RawFormat   string
	ErrorReason string
}

// ResolveMedia returns the canonical media info for a supported filename.
func (v *Validator) ResolveMedia(filename string) (*MediaInfo, error) {
	ext := normalizeExtension(filepath.Ext(filename))
	if ext == "" {
		return nil, fmt.Errorf("file has no extension")
	}

	assetType, isSupported := v.GetAssetTypeByExtension(ext)
	if !isSupported {
		return nil, fmt.Errorf("unsupported file extension: %s", ext)
	}

	mimeType, exists := canonicalMimeByExtension[ext]
	if !exists {
		return nil, fmt.Errorf("no canonical MIME type configured for extension: %s", ext)
	}

	info := &MediaInfo{
		AssetType: assetType,
		Extension: ext,
		MimeType:  mimeType,
		IsRAW:     supportedRAWExts[ext],
		RawFormat: rawFormatByExtension[ext],
	}

	return info, nil
}

// ValidateFile validates a file based on filename only.
func (v *Validator) ValidateFile(filename, contentType string) *ValidationResult {
	info, err := v.ResolveMedia(filename)
	if err != nil {
		return &ValidationResult{
			Valid:       false,
			Extension:   normalizeExtension(filepath.Ext(filename)),
			ErrorReason: err.Error(),
		}
	}

	return &ValidationResult{
		Valid:     true,
		AssetType: info.AssetType,
		Extension: info.Extension,
		MimeType:  info.MimeType,
		IsRAW:     info.IsRAW,
		RawFormat: info.RawFormat,
	}
}

// IsSupported checks if a file extension is supported
func (v *Validator) IsSupported(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	return supportedPhotoExts[ext] ||
		supportedRAWExts[ext] ||
		supportedVideoExts[ext] ||
		supportedAudioExts[ext]
}

// IsSupportedExtension checks if an extension is supported
func (v *Validator) IsSupportedExtension(ext string) bool {
	ext = normalizeExtension(ext)
	return supportedPhotoExts[ext] ||
		supportedRAWExts[ext] ||
		supportedVideoExts[ext] ||
		supportedAudioExts[ext]
}

// GetAssetTypeByExtension determines asset type from file extension
func (v *Validator) GetAssetTypeByExtension(ext string) (assetmeta.AssetType, bool) {
	ext = normalizeExtension(ext)

	if supportedPhotoExts[ext] || supportedRAWExts[ext] {
		return assetmeta.AssetTypePhoto, true
	}
	if supportedVideoExts[ext] {
		return assetmeta.AssetTypeVideo, true
	}
	if supportedAudioExts[ext] {
		return assetmeta.AssetTypeAudio, true
	}

	return "", false
}

// GetAssetTypeByMimeType determines asset type from MIME type
func (v *Validator) GetAssetTypeByMimeType(mimeType string) (assetmeta.AssetType, bool) {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))

	// Try exact match first
	if assetType, exists := mimeTypeToAssetType[mimeType]; exists {
		return assetType, true
	}

	// Fallback to prefix matching
	if strings.HasPrefix(mimeType, "image/") {
		return assetmeta.AssetTypePhoto, true
	}
	if strings.HasPrefix(mimeType, "video/") {
		return assetmeta.AssetTypeVideo, true
	}
	if strings.HasPrefix(mimeType, "audio/") {
		return assetmeta.AssetTypeAudio, true
	}

	return "", false
}

// DetermineAssetType determines asset type from both filename and content type
// This is the main function that should be used throughout the application
func (v *Validator) DetermineAssetType(filename, contentType string) assetmeta.AssetType {
	// Prefer extension-based detection (more reliable)
	if filename != "" {
		if assetType, ok := v.GetAssetTypeByExtension(filepath.Ext(filename)); ok {
			return assetType
		}
	}

	// Fallback to MIME type
	if contentType != "" {
		if assetType, ok := v.GetAssetTypeByMimeType(contentType); ok {
			return assetType
		}
	}

	// Default fallback to photo
	return assetmeta.AssetTypePhoto
}

// IsValidMimeType checks if a MIME type is valid for the given asset type
func (v *Validator) IsValidMimeType(mimeType string, assetType assetmeta.AssetType) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))

	// Check exact match
	if mappedType, exists := mimeTypeToAssetType[mimeType]; exists {
		return mappedType == assetType
	}

	// Check prefix match
	switch assetType {
	case assetmeta.AssetTypePhoto:
		return strings.HasPrefix(mimeType, "image/")
	case assetmeta.AssetTypeVideo:
		return strings.HasPrefix(mimeType, "video/")
	case assetmeta.AssetTypeAudio:
		return strings.HasPrefix(mimeType, "audio/")
	}

	return false
}

// IsRAWFile checks if a file is a RAW camera format
func (v *Validator) IsRAWFile(filename string) bool {
	ext := normalizeExtension(filepath.Ext(filename))
	return supportedRAWExts[ext]
}

// GetMimeTypeFromExtension returns the MIME type for a given extension
func (v *Validator) GetMimeTypeFromExtension(ext string) string {
	ext = normalizeExtension(ext)
	if mimeType, exists := canonicalMimeByExtension[ext]; exists {
		return mimeType
	}

	return "application/octet-stream"
}

// GetSupportedFormats returns all supported formats organized by type
func (v *Validator) GetSupportedFormats() SupportedFormats {
	return SupportedFormats{
		Photos: copyMap(supportedPhotoExts),
		Videos: copyMap(supportedVideoExts),
		Audios: copyMap(supportedAudioExts),
		RAW:    copyMap(supportedRAWExts),
	}
}

// GetSupportedExtensions returns a flat list of all supported extensions
func (v *Validator) GetSupportedExtensions() []string {
	var extensions []string

	for ext := range supportedPhotoExts {
		extensions = append(extensions, ext)
	}
	for ext := range supportedRAWExts {
		extensions = append(extensions, ext)
	}
	for ext := range supportedVideoExts {
		extensions = append(extensions, ext)
	}
	for ext := range supportedAudioExts {
		extensions = append(extensions, ext)
	}

	return extensions
}

// GetSupportedExtensionsByType returns supported extensions for a specific asset type
func (v *Validator) GetSupportedExtensionsByType(assetType assetmeta.AssetType) []string {
	var extensions []string

	switch assetType {
	case assetmeta.AssetTypePhoto:
		for ext := range supportedPhotoExts {
			extensions = append(extensions, ext)
		}
		for ext := range supportedRAWExts {
			extensions = append(extensions, ext)
		}
	case assetmeta.AssetTypeVideo:
		for ext := range supportedVideoExts {
			extensions = append(extensions, ext)
		}
	case assetmeta.AssetTypeAudio:
		for ext := range supportedAudioExts {
			extensions = append(extensions, ext)
		}
	}

	return extensions
}

// Helper function to copy a map
func copyMap(m map[string]bool) map[string]bool {
	result := make(map[string]bool, len(m))
	for k, v := range m {
		result[k] = v
	}
	return result
}

func normalizeExtension(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// FormatValidationError creates a user-friendly validation error message
func (v *Validator) FormatValidationError(result *ValidationResult) string {
	if result.Valid {
		return ""
	}

	if result.ErrorReason != "" {
		return result.ErrorReason
	}

	return "file validation failed for unknown reason"
}

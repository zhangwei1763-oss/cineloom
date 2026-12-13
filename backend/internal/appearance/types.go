package appearance

import "time"

const SettingKey = "appearance"

const (
	AssetLogo     = "logo"
	AssetDarkLogo = "logo-dark"
	AssetVideo    = "video"
	AssetPoster   = "poster"
)

const (
	SchemaVersion        = 7
	logoMaxBytes   int64 = 5 << 20
	posterMaxBytes int64 = 10 << 20
	videoMaxBytes  int64 = 256 << 20
)

const (
	DefaultBrandName = "CineLoom"
	DefaultBrandSlug = "cineloom"
	DefaultSkinID    = "classic"
	DefaultLogoURL   = "/logo.svg"
	DefaultVideoURL  = ""
	DefaultPosterURL = ""
	DefaultHeroTitle = "让一个故事，\n从文字走向银幕。"
)

type Setting struct {
	SchemaVersion             int                   `json:"schemaVersion"`
	BrandName                 string                `json:"brandName"`
	BrandSlug                 string                `json:"brandSlug"`
	AuthHeroTitle             string                `json:"authHeroTitle"`
	AuthHeroDescription       string                `json:"authHeroDescription"`
	LogoResourceID            string                `json:"logoResourceId"`
	DarkLogoResourceID        string                `json:"darkLogoResourceId"`
	LogoFrameEnabled          bool                  `json:"logoFrameEnabled"`
	AuthVideoResourceID       string                `json:"authVideoResourceId"`
	AuthVideoPosterResourceID string                `json:"authVideoPosterResourceId"`
	AuthVideoAutoplay         bool                  `json:"authVideoAutoplay"`
	SkinID                    string                `json:"skinId"`
	SkinThemes                []AppearanceSkinTheme `json:"skinThemes"`
	SEOTitle                  string                `json:"seoTitle"`
	SEODescription            string                `json:"seoDescription"`
	SEOKeywords               string                `json:"seoKeywords"`
	FooterCopyright           string                `json:"footerCopyright"`
	ICPFilingEnabled          bool                  `json:"icpFilingEnabled"`
	ICPFilingNumber           string                `json:"icpFilingNumber"`
}

type PublicSetting struct {
	SchemaVersion             int                 `json:"schemaVersion"`
	BrandName                 string              `json:"brandName"`
	BrandSlug                 string              `json:"brandSlug"`
	AuthHeroTitle             string              `json:"authHeroTitle"`
	AuthHeroDescription       string              `json:"authHeroDescription"`
	LogoURL                   string              `json:"logoUrl"`
	DarkLogoURL               string              `json:"darkLogoUrl"`
	LogoFrameEnabled          bool                `json:"logoFrameEnabled"`
	AuthVideoURL              string              `json:"authVideoUrl"`
	AuthVideoPosterURL        string              `json:"authVideoPosterUrl"`
	AuthVideoAutoplay         bool                `json:"authVideoAutoplay"`
	SkinID                    string              `json:"skinId"`
	ActiveSkin                AppearanceSkinTheme `json:"activeSkin"`
	SEOTitle                  string              `json:"seoTitle"`
	SEODescription            string              `json:"seoDescription"`
	SEOKeywords               string              `json:"seoKeywords"`
	FooterCopyright           string              `json:"footerCopyright"`
	ICPFilingEnabled          bool                `json:"icpFilingEnabled"`
	ICPFilingNumber           string              `json:"icpFilingNumber"`
	LogoConfigured            bool                `json:"logoConfigured"`
	DarkLogoConfigured        bool                `json:"darkLogoConfigured"`
	AuthVideoConfigured       bool                `json:"authVideoConfigured"`
	AuthVideoPosterConfigured bool                `json:"authVideoPosterConfigured"`
	Configured                bool                `json:"configured"`
	Revision                  string              `json:"revision"`
	UpdatedAt                 time.Time           `json:"updatedAt,omitempty"`
}

func DefaultSetting() Setting {
	return Setting{
		SchemaVersion:     SchemaVersion,
		BrandName:         DefaultBrandName,
		BrandSlug:         DefaultBrandSlug,
		AuthHeroTitle:     DefaultHeroTitle,
		AuthVideoAutoplay: true,
		LogoFrameEnabled:  true,
		SkinID:            DefaultSkinID,
		SkinThemes:        DefaultSkinThemes(),
	}
}

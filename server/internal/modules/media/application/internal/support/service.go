package support

import (
	"context"
	"fmt"
	"io"
	"quizzivy/internal/modules/media/application/model"
	"quizzivy/internal/modules/media/application/ports"
	"quizzivy/internal/modules/media/domain"
	"quizzivy/internal/shared/limits"
	"time"
)

// Service carries what the service handlers share: their ports and the helpers they call.
type Service struct {
	Repo   domain.Repository
	Object ports.ObjectStore
	Probe  ports.AudioProbe
	Images ports.ImageProbe
	Videos ports.VideoProbe
	Now    func() time.Time
	TTL    time.Duration
	Quota  int64
	Limits *limits.Reader
	// Reach is what lets a student reach an asset beside their own attempts.
	Reach []ports.StudentReach
	// large holds the one upload this process takes that is larger than audio
	// may be, so that a few at once cannot fill the disk they wait on.
	large chan struct{}
}

// Bounds returns what one owner's library may hold and what every stored file
// may come to, nil for no limit: the usage limits when the service reads them,
// and Quota with no centre limit when it does not.
func (s *Service) Bounds(ctx context.Context) (int64, *int64, error) {
	if s.Limits == nil {
		return s.Quota, nil, nil
	}
	resolved, err := s.Limits.Read(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	quota, ok := resolved.Of(limits.MediaPerTeacherBytes)
	if !ok {
		quota = s.Quota
	}
	var storage *int64
	if v, ok := resolved.Of(limits.StorageBytes); ok {
		storage = &v
	}
	return quota, storage, nil
}

// WithLimits sets where the usage limits are read, which then replace Quota.
func (s *Service) WithLimits(reader limits.Reader) *Service {
	s.Limits = &reader
	return s
}

func NewService(repo domain.Repository, object ports.ObjectStore, probe ports.AudioProbe) *Service {
	return &Service{Repo: repo, Object: object, Probe: probe, Now: time.Now, TTL: DefaultSignedURLTTL, Quota: domain.DefaultOwnerQuotaBytes, large: make(chan struct{}, 1)}
}

// WithImageProbe sets what reads an image's pixel size at upload. Without
// one, images are stored with no size.
func (s *Service) WithImageProbe(images ports.ImageProbe) *Service {
	s.Images = images
	return s
}

// WithVideoProbe sets what tells a video from audio in the same container.
// Without one no file is a video, and an MP4 is audio as before.
func (s *Service) WithVideoProbe(videos ports.VideoProbe) *Service {
	s.Videos = videos
	return s
}

// WithOwnerQuota sets the bytes one owner's library may hold, from
// configuration. A non-positive value keeps the default rather than refusing
// every upload.
func (s *Service) WithOwnerQuota(bytes int64) *Service {
	if bytes > 0 {
		s.Quota = bytes
	}
	return s
}

// WithSignedURLTTL sets the signature lifetime from configuration. A
// non-positive value keeps the default rather than minting URLs that are
// already expired.
func (s *Service) WithSignedURLTTL(ttl time.Duration) *Service {
	if ttl > 0 {
		s.TTL = ttl
	}
	return s
}

// Lifetime is how long a URL of asset is signed for: the lifetime this service
// is given, and as long again as the asset plays. A player asks for the file in
// pieces as it goes, and storage refuses the piece it asks for once the URL has
// expired, so a URL that ends first cuts a long recording off (T-V11.8).
func (s *Service) Lifetime(asset domain.Asset) time.Duration {
	if asset.DurationMs == nil {
		return s.TTL
	}
	return s.TTL + time.Duration(*asset.DurationMs)*time.Millisecond
}

func (s *Service) Identify(r io.ReaderAt, size int64) (domain.Kind, string, *int, error) {
	head := make([]byte, 16)
	if n, err := r.ReadAt(head, 0); err != nil && n < 12 {
		return "", "", nil, fmt.Errorf("%w: too short to identify", domain.ErrUnsupportedType)
	}

	if mime := SniffImage(head); mime != "" {
		return domain.KindImage, mime, nil, nil
	}

	if s.Videos != nil {
		mime, durationMs, ok, err := s.Videos.Video(r, size)
		if err != nil {
			return "", "", nil, err
		}
		if ok {
			return domain.KindVideo, mime, &durationMs, nil
		}
	}

	mime, durationMs, err := s.Probe.Audio(r, size)
	if err != nil {
		return "", "", nil, err
	}
	return domain.KindAudio, mime, &durationMs, nil
}

// Describe fills what a library row shows beyond its own columns: the
// published versions that reference it (every owner's counted, only the
// asset owner's own named, T-R7.7), the words and lessons that use it, under
// the same rule, how many live questions use it, and a
// signed URL, since the bucket is private (§11.2).
func (s *Service) Describe(ctx context.Context, assets []domain.Asset) error {
	ids := make([]string, len(assets))
	for i := range assets {
		ids[i] = assets[i].ID
	}
	uses, err := s.Repo.VersionUses(ctx, ids)
	if err != nil {
		return err
	}
	questions, err := s.Repo.QuestionCounts(ctx, ids)
	if err != nil {
		return err
	}
	courses, err := s.Repo.CourseUses(ctx, ids)
	if err != nil {
		return err
	}
	for i := range assets {
		url, err := s.Object.SignedURL(ctx, assets[i].StorageKey, s.Lifetime(assets[i]))
		if err != nil {
			return err
		}
		assets[i].URL = url
		assets[i].UsedIn = uses[assets[i].ID].Tests
		assets[i].UsageCount = uses[assets[i].ID].Count
		assets[i].QuestionCount = questions[assets[i].ID]
		assets[i].CourseUses = courses[assets[i].ID]
	}
	return nil
}

// SignRetired gives a file that left the library the signed URL its owner
// downloads it from.
func (s *Service) SignRetired(ctx context.Context, retired domain.Retired) (domain.Retired, error) {
	url, err := s.Object.SignedURL(ctx, retired.Asset.StorageKey, s.Lifetime(retired.Asset))
	if err != nil {
		return domain.Retired{}, err
	}
	retired.Asset.URL = url
	return retired, nil
}

// Mint signs a URL that lasts the asset's Lifetime, or until the moment given
// when that is later, up to LongestSignedURL.
func (s *Service) Mint(ctx context.Context, asset domain.Asset, until time.Time) (model.SignedURLResult, error) {
	now := s.Now()
	lifetime := max(s.Lifetime(asset), min(until.Sub(now), LongestSignedURL))
	url, err := s.Object.SignedURL(ctx, asset.StorageKey, lifetime)
	if err != nil {
		return model.SignedURLResult{}, err
	}
	return model.SignedURLResult{URL: url, ExpiresAt: now.Add(lifetime)}, nil
}

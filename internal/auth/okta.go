package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"restapiwithpaginationv2/internal/config"
	"restapiwithpaginationv2/internal/models"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/rs/zerolog/log"
)

const oktaVerifyTimeout = 5 * time.Second

// UserSyncer defines the minimal JIT provisioning contract required by OktaVerifier.
// *models.UserRepository satisfies this interface implicitly.
type UserSyncer interface {
	UpsertSSOUser(ctx context.Context, email, firstName, lastName, role string) (*models.User, error)
}

// idTokenVerifier abstracts *oidc.IDTokenVerifier for clean unit testing without network calls.
type idTokenVerifier interface {
	Verify(ctx context.Context, rawIDToken string) (*oidc.IDToken, error)
}

type oktaTokenClaims struct {
	Email      string   `json:"email"`
	Sub        string   `json:"sub"`
	GivenName  string   `json:"given_name"`
	FamilyName string   `json:"family_name"`
	Name       string   `json:"name"`
	Groups     []string `json:"groups"`
}

// OktaVerifier validates RS256 Okta Access Tokens via cached JWKS public keys,
// maps Okta groups to internal RBAC roles, and performs JIT user provisioning.
type OktaVerifier struct {
	verifier    idTokenVerifier
	syncer      UserSyncer
	adminGroup  string
	viewerGroup string
}

// NewOktaVerifier initializes OIDC discovery and JWKS caching for the configured Okta issuer.
func NewOktaVerifier(ctx context.Context, cfg config.OktaConfig, syncer UserSyncer) (*OktaVerifier, error) {
	if cfg.Issuer == "" {
		return nil, errors.New("OKTA_ISSUER is required to initialize OktaVerifier")
	}

	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("initializing okta oidc provider: %w", err)
	}

	audience := cfg.Audience
	if audience == "" {
		audience = "api://default"
	}

	verifier := provider.Verifier(&oidc.Config{
		ClientID: audience,
	})

	return newOktaVerifierWithIDVerifier(verifier, cfg, syncer), nil
}

func newOktaVerifierWithIDVerifier(verifier idTokenVerifier, cfg config.OktaConfig, syncer UserSyncer) *OktaVerifier {
	adminGroup := cfg.AdminGroup
	if adminGroup == "" {
		adminGroup = "app-admins"
	}
	viewerGroup := cfg.ViewerGroup
	if viewerGroup == "" {
		viewerGroup = "app-viewers"
	}

	return &OktaVerifier{
		verifier:    verifier,
		syncer:      syncer,
		adminGroup:  adminGroup,
		viewerGroup: viewerGroup,
	}
}

// ParseAccessToken verifies an Okta RS256 Access Token, maps Okta groups to an internal role,
// upserts the user into PostgreSQL (JIT provisioning), and returns normalized AuthClaims.
func (v *OktaVerifier) ParseAccessToken(tokenStr string) (*AuthClaims, error) {
	ctx, cancel := context.WithTimeout(context.Background(), oktaVerifyTimeout)
	defer cancel()

	idToken, err := v.verifier.Verify(ctx, tokenStr)
	if err != nil {
		return nil, fmt.Errorf("verifying okta access token: %w", err)
	}

	var rawClaims oktaTokenClaims
	if err := idToken.Claims(&rawClaims); err != nil {
		return nil, fmt.Errorf("extracting okta token claims: %w", err)
	}

	email := strings.TrimSpace(strings.ToLower(rawClaims.Email))
	if email == "" && strings.Contains(rawClaims.Sub, "@") {
		// Okta custom authorization servers often place the user's email in "sub"
		email = strings.TrimSpace(strings.ToLower(rawClaims.Sub))
	}
	if email == "" {
		return nil, errors.New("okta access token missing email/sub claim")
	}

	role := v.mapGroupsToRole(rawClaims.Groups)
	firstName, lastName := extractNames(rawClaims)
	subject := idToken.Subject

	if v.syncer != nil {
		dbUser, err := v.syncer.UpsertSSOUser(ctx, email, firstName, lastName, role)
		if err != nil {
			return nil, fmt.Errorf("jit syncing okta user: %w", err)
		}
		subject = dbUser.ID
		role = dbUser.Role
	}

	return &AuthClaims{
		Email: email,
		Role:  role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: subject,
		},
	}, nil
}

func (v *OktaVerifier) mapGroupsToRole(groups []string) string {
	role := RoleUser
	for _, g := range groups {
		switch strings.TrimSpace(g) {
		case v.adminGroup:
			return RoleAdmin
		case v.viewerGroup:
			role = RoleViewer
		}
	}
	return role
}

func extractNames(c oktaTokenClaims) (string, string) {
	first := strings.TrimSpace(c.GivenName)
	last := strings.TrimSpace(c.FamilyName)
	if first != "" || last != "" {
		return first, last
	}
	if full := strings.TrimSpace(c.Name); full != "" {
		parts := strings.Fields(full)
		if len(parts) == 1 {
			return parts[0], ""
		}
		return parts[0], strings.Join(parts[1:], " ")
	}
	return "", ""
}

// CompositeVerifier enables resilient Dual-Mode authentication:
//   - If Okta SSO is configured, it validates Okta RS256 Access Tokens first.
//   - If the token is a local HS256 JWT (or Okta is disabled/unreachable), it seamlessly
//     falls back to local TokenManager verification so local login accounts keep working.
type CompositeVerifier struct {
	okta  TokenVerifier
	local TokenVerifier
}

func NewCompositeVerifier(okta, local TokenVerifier) *CompositeVerifier {
	return &CompositeVerifier{
		okta:  okta,
		local: local,
	}
}

func (c *CompositeVerifier) ParseAccessToken(tokenStr string) (*AuthClaims, error) {
	if c.okta != nil {
		claims, err := c.okta.ParseAccessToken(tokenStr)
		if err == nil {
			return claims, nil
		}
		// Explicitly block deactivated SSO users without falling through to local JWT
		if errors.Is(err, models.ErrSSOUserInactive) {
			return nil, err
		}
		log.Debug().Err(err).Msg("okta token verification failed; attempting local JWT fallback")
	}

	if c.local != nil {
		return c.local.ParseAccessToken(tokenStr)
	}

	return nil, errors.New("no token verifier configured")
}

// Goal of this Okta.go file:
//  Okta RS256 Access Token verifier, group-to-role mapper, JIT user sync consumer interface (UserSyncer), and resilient dual-mode CompositeVerifier.

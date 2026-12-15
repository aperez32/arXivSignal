// Package claude builds the Anthropic client.
//
// Locally the SDK finds credentials on its own (ANTHROPIC_API_KEY, or an `ant auth login`
// profile). On AWS, set ASIG_WIF=aws and the client authenticates with workload identity
// federation: it asks AWS STS for a short-lived web identity token signed for the Lambda's IAM
// role and exchanges it with Anthropic, so no API key exists anywhere. The SDK calls the token
// function again whenever its cached token enters the refresh window.
//
// Federation settings (from the Claude Console's "Connect workload" wizard; not secrets):
//
//	ANTHROPIC_FEDERATION_RULE_ID  fdrl_...           required
//	ANTHROPIC_ORGANIZATION_ID     organization UUID  required
//	ANTHROPIC_SERVICE_ACCOUNT_ID  svac_...           optional
//	ANTHROPIC_WORKSPACE_ID        wrkspc_...         optional (needed if the rule spans workspaces)
package claude

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const (
	Audience     = "https://api.anthropic.com"
	tokenSeconds = 900 // the IAM policy caps tokens at 15 minutes
)

// NewClient returns a client using federation when ASIG_WIF=aws, else the SDK's default lookup.
func NewClient(ctx context.Context, extra ...option.RequestOption) (anthropic.Client, error) {
	if os.Getenv("ASIG_WIF") != "aws" {
		return anthropic.NewClient(extra...), nil
	}
	fed, err := federationFromEnv()
	if err != nil {
		return anthropic.Client{}, err
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return anthropic.Client{}, fmt.Errorf("claude: AWS config: %w", err)
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	// GetWebIdentityToken is not served by the global STS endpoint; the regional client is.
	stsClient := sts.NewFromConfig(cfg)
	opts := append([]option.RequestOption{option.WithFederationTokenProvider(STSTokenFunc(stsClient), fed)}, extra...)
	return anthropic.NewClient(opts...), nil
}

type tokenAPI interface {
	GetWebIdentityToken(context.Context, *sts.GetWebIdentityTokenInput, ...func(*sts.Options)) (*sts.GetWebIdentityTokenOutput, error)
}

// STSTokenFunc mints an RS256 token for Anthropic's audience from the caller's AWS role.
func STSTokenFunc(api tokenAPI) option.IdentityTokenFunc {
	return func(ctx context.Context) (string, error) {
		out, err := api.GetWebIdentityToken(ctx, &sts.GetWebIdentityTokenInput{
			Audience:         []string{Audience},
			SigningAlgorithm: aws.String("RS256"),
			DurationSeconds:  aws.Int32(tokenSeconds),
		})
		if err != nil {
			return "", fmt.Errorf("claude: STS GetWebIdentityToken: %w", err)
		}
		if out.WebIdentityToken == nil || *out.WebIdentityToken == "" {
			return "", fmt.Errorf("claude: STS returned an empty token")
		}
		return *out.WebIdentityToken, nil
	}
}

func federationFromEnv() (option.FederationOptions, error) {
	f := option.FederationOptions{
		FederationRuleID: os.Getenv("ANTHROPIC_FEDERATION_RULE_ID"),
		OrganizationID:   os.Getenv("ANTHROPIC_ORGANIZATION_ID"),
		ServiceAccountID: os.Getenv("ANTHROPIC_SERVICE_ACCOUNT_ID"),
		WorkspaceID:      os.Getenv("ANTHROPIC_WORKSPACE_ID"),
	}
	var missing []string
	if f.FederationRuleID == "" {
		missing = append(missing, "ANTHROPIC_FEDERATION_RULE_ID")
	}
	if f.OrganizationID == "" {
		missing = append(missing, "ANTHROPIC_ORGANIZATION_ID")
	}
	if len(missing) > 0 {
		return f, fmt.Errorf("claude: ASIG_WIF=aws but %s not set", strings.Join(missing, ", "))
	}
	return f, nil
}

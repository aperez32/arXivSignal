package claude

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

type fakeSTS struct {
	got *sts.GetWebIdentityTokenInput
	out *sts.GetWebIdentityTokenOutput
	err error
}

func (f *fakeSTS) GetWebIdentityToken(_ context.Context, in *sts.GetWebIdentityTokenInput, _ ...func(*sts.Options)) (*sts.GetWebIdentityTokenOutput, error) {
	f.got = in
	return f.out, f.err
}

func TestSTSTokenFuncRequestsAnthropicAudience(t *testing.T) {
	f := &fakeSTS{out: &sts.GetWebIdentityTokenOutput{WebIdentityToken: aws.String("jwt")}}
	tok, err := STSTokenFunc(f)(context.Background())
	if err != nil || tok != "jwt" {
		t.Fatalf("got %q, %v", tok, err)
	}
	if len(f.got.Audience) != 1 || f.got.Audience[0] != Audience ||
		aws.ToString(f.got.SigningAlgorithm) != "RS256" || aws.ToInt32(f.got.DurationSeconds) != 900 {
		t.Fatalf("unexpected request %+v", f.got)
	}
}

func TestSTSTokenFuncErrors(t *testing.T) {
	if _, err := STSTokenFunc(&fakeSTS{err: errors.New("denied")})(context.Background()); err == nil {
		t.Fatal("expected error from STS failure")
	}
	if _, err := STSTokenFunc(&fakeSTS{out: &sts.GetWebIdentityTokenOutput{}})(context.Background()); err == nil {
		t.Fatal("expected error for empty token")
	}
}

func TestFederationRequiresRuleAndOrg(t *testing.T) {
	t.Setenv("ASIG_WIF", "aws")
	t.Setenv("ANTHROPIC_FEDERATION_RULE_ID", "")
	t.Setenv("ANTHROPIC_ORGANIZATION_ID", "")
	_, err := NewClient(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ANTHROPIC_FEDERATION_RULE_ID, ANTHROPIC_ORGANIZATION_ID") {
		t.Fatalf("err = %v", err)
	}
}

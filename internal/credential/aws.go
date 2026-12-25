package credential

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	defaultSessionName = "ainfra"
	defaultAWSDuration = time.Hour
	leastAWSDuration   = 15 * time.Minute
	mostAWSDuration    = 12 * time.Hour

	fieldAccessKeyID     = "accessKeyId"
	fieldSecretAccessKey = "secretAccessKey"
	fieldSessionToken    = "sessionToken"
)

var (
	regionPattern      = regexp.MustCompile(`^[a-z]{2,}(-[a-z]+)+-[0-9]{1,2}$`)
	rolePattern        = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):iam::([0-9]{12}):role/([\x21-\x7e]+/)?([A-Za-z0-9_+=,.@-]{1,64})$`)
	sessionNamePattern = regexp.MustCompile(`^[A-Za-z0-9_+=,.@-]{2,64}$`)
)

// AWSRole selects the role that AWS STS lets ainfra assume.
type AWSRole struct {
	Region, Endpoint, RoleARN, SessionName string
	Duration                               time.Duration
}

func parseAWSProfile(node *yaml.Node) (Profile, error) {
	var value struct {
		Provider        string `yaml:"provider"`
		Region          string `yaml:"region"`
		Endpoint        string `yaml:"endpoint"`
		CAFile          string `yaml:"caFile"`
		RoleARN         string `yaml:"roleArn"`
		SessionName     string `yaml:"sessionName"`
		JWTFile         string `yaml:"jwtFile"`
		Field           string `yaml:"field"`
		Duration        string `yaml:"duration"`
		MinimumLifetime string `yaml:"minimumLifetime"`
	}
	if err := strict(node, &value); err != nil {
		return Profile{}, err
	}
	present := mapping(node)
	role := AWSRole{Region: value.Region, Endpoint: value.Endpoint, RoleARN: value.RoleARN,
		SessionName: defaultSessionName, Duration: defaultAWSDuration}
	if !regionPattern.MatchString(value.Region) {
		return Profile{}, errors.New("region is not the name of an AWS region")
	}
	partition := rolePattern.FindStringSubmatch(value.RoleARN)
	if partition == nil {
		return Profile{}, errors.New("roleArn is not the ARN of an IAM role")
	}
	if !present["endpoint"] {
		role.Endpoint = "https://sts." + value.Region + ".amazonaws.com"
		if partition[1] == "aws-cn" {
			role.Endpoint += ".cn"
		}
	}
	if err := checkAddress("endpoint", role.Endpoint); err != nil {
		return Profile{}, err
	}
	if present["caFile"] && !absolute(value.CAFile) {
		return Profile{}, errors.New("caFile must be an absolute path")
	}
	if present["sessionName"] {
		if !sessionNamePattern.MatchString(value.SessionName) {
			return Profile{}, errors.New("sessionName must have 2 to 64 letters, digits, or characters of _+=,.@-")
		}
		role.SessionName = value.SessionName
	}
	if !absolute(value.JWTFile) {
		return Profile{}, errors.New("jwtFile must be an absolute path")
	}
	switch value.Field {
	case fieldAccessKeyID, fieldSecretAccessKey, fieldSessionToken:
	default:
		return Profile{}, errors.New("field must be accessKeyId, secretAccessKey, or sessionToken")
	}
	lifetime := defaultMinimumLifetime
	var err error
	if present["duration"] {
		if role.Duration, err = parseDuration("duration", value.Duration); err != nil {
			return Profile{}, err
		}
	}
	if role.Duration < leastAWSDuration || role.Duration > mostAWSDuration {
		return Profile{}, errors.New("duration must be between 15m and 12h")
	}
	if present["minimumLifetime"] {
		if lifetime, err = parseMinimumLifetime(value.MinimumLifetime); err != nil {
			return Profile{}, err
		}
	}
	if lifetime >= role.Duration {
		return Profile{}, errors.New("minimumLifetime must be shorter than duration")
	}
	return Profile{Provider: value.Provider, CAFile: value.CAFile, Auth: Auth{JWTFile: value.JWTFile},
		Field: value.Field, MinimumLifetime: lifetime, AWS: role}, nil
}

// awsSession holds the temporary credentials of one assumed role. AWS offers
// no operation that renews or revokes them; they end by themselves.
type awsSession struct {
	client    *http.Client
	role      AWSRole
	delivered bool
	expires   time.Time
	answer    awsAnswer
}

type awsAnswer struct {
	XMLName xml.Name `xml:"AssumeRoleWithWebIdentityResponse"`
	Result  struct {
		Credentials struct {
			AccessKeyID     string    `xml:"AccessKeyId"`
			SecretAccessKey string    `xml:"SecretAccessKey"`
			SessionToken    string    `xml:"SessionToken"`
			Expiration      time.Time `xml:"Expiration"`
		} `xml:"Credentials"`
		User struct {
			ARN string `xml:"Arn"`
			ID  string `xml:"AssumedRoleId"`
		} `xml:"AssumedRoleUser"`
		Issuer   string `xml:"Provider"`
		Audience string `xml:"Audience"`
		Subject  string `xml:"SubjectFromWebIdentityToken"`
	} `xml:"AssumeRoleWithWebIdentityResult"`
}

// openAWS assumes the role. Without read, it asks for the shortest session and
// keeps only its identity.
func openAWS(ctx context.Context, name string, profile Profile, read bool,
	redactor *security.Redactor,
) (*awsSession, error) {
	session := &awsSession{role: profile.AWS, delivered: read}
	client, err := baoClient(profile)
	if err != nil {
		return session, fileFailure(name, err)
	}
	session.client = client
	token, err := readIdentityToken(profile.Auth.JWTFile, redactor)
	if err != nil {
		return session, fileFailure(name, err)
	}
	duration := leastAWSDuration
	if read {
		duration = profile.AWS.Duration
	}
	if err := session.assume(ctx, token, duration, redactor); err != nil {
		return session, acquisition(name, err)
	}
	return session, nil
}

func (session *awsSession) assume(ctx context.Context, token string, duration time.Duration,
	redactor *security.Redactor,
) error {
	started := time.Now()
	contents, err := send(ctx, session.client, webRequest{method: http.MethodPost, url: session.role.Endpoint + "/",
		header: map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "text/xml"},
		body: url.Values{"Action": {"AssumeRoleWithWebIdentity"}, "Version": {"2011-06-15"},
			"RoleArn": {session.role.RoleARN}, "RoleSessionName": {session.role.SessionName},
			"WebIdentityToken": {token},
			"DurationSeconds":  {strconv.Itoa(int(duration / time.Second))}}.Encode()})
	if err != nil {
		return fmt.Errorf("the role could not be assumed: %w", err)
	}
	defer clear(contents)
	if xml.Unmarshal(contents, &session.answer) != nil {
		return errors.New("the answer is not valid")
	}
	result := session.answer.Result
	redactor.Add(result.Credentials.AccessKeyID)
	redactor.Add(result.Credentials.SecretAccessKey)
	redactor.Add(result.Credentials.SessionToken)
	if result.Credentials.AccessKeyID == "" || result.Credentials.SecretAccessKey == "" ||
		result.Credentials.SessionToken == "" || result.Credentials.Expiration.IsZero() {
		return errors.New("the answer contains no complete credential")
	}
	if result.Issuer == "" || result.Subject == "" || !session.expectedRole() {
		return errors.New("the answer does not describe the requested role")
	}
	// The clock of this machine can differ from the one of AWS. The earlier end
	// counts.
	session.expires = result.Credentials.Expiration
	if limit := started.Add(duration); limit.Before(session.expires) {
		session.expires = limit
	}
	return nil
}

// expectedRole compares the principal in the answer with the requested role.
func (session *awsSession) expectedRole() bool {
	role := rolePattern.FindStringSubmatch(session.role.RoleARN)
	user := session.answer.Result.User
	identifier, found := strings.CutSuffix(user.ID, ":"+session.role.SessionName)
	return found && identifier != "" && user.ARN == fmt.Sprintf("arn:%s:sts::%s:assumed-role/%s/%s",
		role[1], role[2], role[4], session.role.SessionName)
}

func (session *awsSession) found(profile Profile) (source, error) {
	result := session.answer.Result
	found := source{authority: map[string]any{"endpoint": session.role.Endpoint, "region": session.role.Region,
		"roleArn": session.role.RoleARN, "roleId": strings.TrimSuffix(result.User.ID, ":"+session.role.SessionName),
		"sessionName": session.role.SessionName, "issuer": result.Issuer, "audience": result.Audience,
		"subject": result.Subject, "field": profile.Field}}
	if !session.delivered {
		return found, nil
	}
	switch profile.Field {
	case fieldAccessKeyID:
		found.value = result.Credentials.AccessKeyID
	case fieldSecretAccessKey:
		found.value = result.Credentials.SecretAccessKey
	default:
		found.value = result.Credentials.SessionToken
	}
	return found, nil
}

func (session *awsSession) remaining() time.Duration { return time.Until(session.expires) }

// refresh does nothing: a running engine could not receive new credentials.
func (session *awsSession) refresh(context.Context) error { return nil }

func (session *awsSession) close(context.Context) error {
	if session.client != nil {
		session.client.CloseIdleConnections()
	}
	return nil
}

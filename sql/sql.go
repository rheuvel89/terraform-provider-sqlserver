package sql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"terraform-provider-sqlserver/sqlserver/model"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/azuread"
	"github.com/microsoft/go-mssqldb/msdsn"
	"github.com/pkg/errors"
)

type factory struct{}

func GetFactory() model.ConnectorFactory {
	return new(factory)
}

func (f factory) GetConnector(data *schema.ResourceData, host string, port string, login interface{}) (interface{}, error) {

	connector := &Connector{
		Host:    host,
		Port:    port,
		Timeout: data.Timeout(schema.TimeoutRead),
	}

	if sqlLogin, ok := login.(model.SqlLogin); ok {
		connector.Login = &LoginUser{
			Username: sqlLogin.Username,
			Password: sqlLogin.Password,
		}
	}

	if azureLogin, ok := login.(model.AzureLogin); ok {
		connector.AzureLogin = &AzureLogin{
			TenantID:     azureLogin.TenantID,
			ClientID:     azureLogin.ClientID,
			ClientSecret: azureLogin.ClientSecret,
		}
	}

	if fedauthMSI, ok := login.(model.FedauthMSI); ok {
		connector.FedauthMSI = &FedauthMSI{
			UserID: fedauthMSI.UserID,
		}
	}

	return connector, nil
}

type Connector struct {
	Host       string `json:"host"`
	Port       string `json:"port"`
	Database   string `json:"database"`
	Login      *LoginUser
	AzureLogin *AzureLogin
	FedauthMSI *FedauthMSI
	Timeout    time.Duration `json:"timeout,omitempty"`
	Token      string
}

type LoginUser struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type AzureLogin struct {
	TenantID     string `json:"tenant_id,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`

	// The credential is created once and reused, so azidentity's in-memory
	// token cache serves new connections until the token nears expiry.
	credentialOnce sync.Once
	credential     azcore.TokenCredential
	credentialErr  error
}

type FedauthMSI struct {
	UserID string `json:"user_id,omitempty"`
}

func (c *Connector) PingContext(ctx context.Context) error {
	db, err := c.db()
	if err != nil {
		return err
	}

	err = db.PingContext(ctx)
	if err != nil {
		return errors.Wrap(err, "In ping")
	}

	return nil
}

// Execute an SQL statement and ignore the results
func (c *Connector) ExecContext(ctx context.Context, command string, args ...interface{}) error {
	db, err := c.db()
	if err != nil {
		return err
	}
	defer db.Close()

	_, err = db.ExecContext(ctx, command, args...)
	if err != nil {
		return err
	}

	return nil
}

func (c *Connector) QueryContext(ctx context.Context, query string, scanner func(*sql.Rows) error, args ...interface{}) error {
	db, err := c.db()
	if err != nil {
		return err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	err = scanner(rows)
	if err != nil {
		return err
	}

	return nil
}

func (c *Connector) QueryRowContext(ctx context.Context, query string, scanner func(*sql.Row) error, args ...interface{}) error {
	db, err := c.db()
	if err != nil {
		return err
	}
	defer db.Close()

	row := db.QueryRowContext(ctx, query, args...)
	if row.Err() != nil {
		return row.Err()
	}

	return scanner(row)
}

func (c *Connector) db() (*sql.DB, error) {
	if c == nil {
		panic("No connector")
	}
	conn, err := c.connector()
	if err != nil {
		return nil, err
	}
	if db, err := connectLoop(conn, c.Timeout); err != nil {
		return nil, err
	} else {
		return db, nil
	}
}

func (c *Connector) connector() (driver.Connector, error) {
	query := url.Values{}
	host := fmt.Sprintf("%s:%s", c.Host, c.Port)
	if c.Database != "" {
		query.Set("database", c.Database)
	}
	if c.Login != nil || c.AzureLogin != nil {
		connectionString := (&url.URL{
			Scheme:   "sqlserver",
			User:     c.userPassword(),
			Host:     host,
			RawQuery: query.Encode(),
		}).String()
		if c.Login != nil {
			return mssql.NewConnector(connectionString)
		}
		config, err := msdsn.Parse(connectionString)
		if err != nil {
			return nil, err
		}
		return mssql.NewSecurityTokenConnector(config, c.tokenProvider)
	}
	if c.FedauthMSI != nil {
		query.Set("fedauth", "ActiveDirectoryManagedIdentity")
		if c.FedauthMSI.UserID != "" {
			query.Set("user id", c.FedauthMSI.UserID)
		}
	} else {
		query.Set("fedauth", "ActiveDirectoryDefault")
	}
	connectionString := (&url.URL{
		Scheme:   "sqlserver",
		Host:     host,
		RawQuery: query.Encode(),
	}).String()
	return azuread.NewConnector(connectionString)
}

func (c *Connector) userPassword() *url.Userinfo {
	if c.Login != nil {
		return url.UserPassword(c.Login.Username, c.Login.Password)
	}
	return nil
}

// azureSQLScope is the OAuth2 scope for Azure SQL Database and Azure SQL
// Managed Instance in the public cloud.
const azureSQLScope = "https://database.windows.net/.default"

// tokenProvider returns an access token for the configured service principal.
// go-mssqldb calls it each time it opens a new physical connection.
func (c *Connector) tokenProvider(ctx context.Context) (string, error) {
	admin := c.AzureLogin
	admin.credentialOnce.Do(func() {
		admin.credential, admin.credentialErr = azidentity.NewClientSecretCredential(admin.TenantID, admin.ClientID, admin.ClientSecret, nil)
	})
	if admin.credentialErr != nil {
		return "", errors.Wrap(admin.credentialErr, "error retrieving access token")
	}

	token, err := admin.credential.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{azureSQLScope}})
	if err != nil {
		return "", errors.Wrap(err, "error retrieving access token")
	}

	c.Token = token.Token

	return token.Token, nil
}

func connectLoop(connector driver.Connector, timeout time.Duration) (*sql.DB, error) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	timeoutExceeded := time.After(timeout)
	for {
		select {
		case <-timeoutExceeded:
			return nil, fmt.Errorf("db connection failed after %s timeout", timeout)

		case <-ticker.C:
			db, err := connect(connector)
			if err == nil {
				return db, nil
			}
			if strings.Contains(strings.ToLower(err.Error()), "login failed") {
				return nil, err
			}
			if strings.Contains(strings.ToLower(err.Error()), "login error") {
				return nil, err
			}
			if strings.Contains(err.Error(), "error retrieving access token") {
				return nil, err
			}
			if strings.Contains(err.Error(), "AuthenticationFailedError") {
				return nil, err
			}
			if strings.Contains(err.Error(), "credential") {
				return nil, err
			}
			if strings.Contains(err.Error(), "request failed") {
				return nil, err
			}
			log.Println(errors.Wrap(err, "failed to connect to database"))
		}
	}
}

func connect(connector driver.Connector) (*sql.DB, error) {
	db := sql.OpenDB(connector)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

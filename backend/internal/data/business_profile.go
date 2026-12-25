package data

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (s *Store) ConsumerProvider(ctx context.Context, ns, id string) (string, string, error) {
	var provider, username string
	err := s.QueryRow(ctx, `select coalesce(u.provider,''),coalesce(u."providerUsername",'') from "ServiceAccess" sa join "Environment" e on e.id=sa."productEnvironment"
 join "Product" p on p.id=e.product left join "Application" a on a.id=sa.application left join "User" u on u.id=a.owner
 where sa.consumer::text=$1 and p.namespace=$2 order by sa.id limit 1`, id, ns).Scan(&provider, &username)
	return provider, username, err
}

const bceidNS = "http://www.bceid.ca/webservices/Client/V10/"

type accountDetail struct {
	Service       string `xml:"onlineServiceId"`
	RequesterType string `xml:"requesterAccountTypeCode"`
	GUID          string `xml:"requesterUserGuid"`
	User          string `xml:"userId"`
	AccountType   string `xml:"accountTypeCode"`
}

// BCeID exposes a single SOAP 1.1 operation used by the Portal. Read the
// configured service location without following WSDL imports or redirects.
func BusinessProfile(ctx context.Context, username string) (any, error) {
	get := func(key string) string { return os.Getenv("BCeID_WEB_SERVICE_" + key) }
	wsdl, err := url.Parse(get("WSDL"))
	if err != nil || wsdl.Scheme != "https" || wsdl.Host == "" || wsdl.User != nil || username == "" || get("AUTH_USER_NAME") == "" || get("AUTH_USER_PASSWORD") == "" {
		return nil, ErrFlow
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	invoke := func(endpoint *url.URL, body []byte, out any) error {
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.SetBasicAuth(get("AUTH_USER_NAME"), get("AUTH_USER_PASSWORD"))
		if body != nil {
			req.Header.Set("Content-Type", "text/xml; charset=utf-8")
			req.Header.Set("SOAPAction", `"`+bceidNS+`getAccountDetail"`)
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return Status(resp.StatusCode)
		}
		return xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	}
	var spec struct {
		Ports []struct {
			Location string `xml:"location,attr"`
		} `xml:"service>port>address"`
	}
	if err = invoke(wsdl, nil, &spec); err != nil {
		return nil, err
	}
	if len(spec.Ports) == 0 {
		return nil, ErrFlow
	}
	endpoint, err := url.Parse(spec.Ports[0].Location)
	if err != nil || endpoint.Scheme != "https" || !strings.EqualFold(endpoint.Host, wsdl.Host) || endpoint.User != nil {
		return nil, ErrFlow
	}
	account := accountDetail{get("ONLINE_SERVICE_ID"), "Internal", get("REQUESTER_USER_GUID"), username, "Business"}
	if account.Service == "" || account.GUID == "" {
		return nil, ErrFlow
	}
	payload, err := xml.Marshal(struct {
		XMLName xml.Name      `xml:"http://www.bceid.ca/webservices/Client/V10/ getAccountDetail"`
		Account accountDetail `xml:"accountDetailRequest"`
	}{Account: account})
	if err != nil {
		return nil, err
	}
	envelope := `<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body>` + string(payload) + `</soap:Body></soap:Envelope>`
	var response struct {
		Result profileResult `xml:"Body>getAccountDetailResponse>getAccountDetailResult"`
	}
	if err = invoke(endpoint, []byte(envelope), &response); err != nil {
		return nil, err
	}
	return response.Result.profile()
}

type profileResult struct {
	Code              string `xml:"code"`
	Failure           string `xml:"failureCode"`
	DisplayName       string `xml:"account>displayName>value"`
	First             string `xml:"account>individualIdentity>name>firstname>value"`
	Last              string `xml:"account>individualIdentity>name>surname>value"`
	Email             string `xml:"account>contact>email>value"`
	Suspended         bool   `xml:"account>state>isSuspended>value"`
	Disabled          bool   `xml:"account>state>isManagerDisabled>value"`
	Type              string `xml:"account>business>type>code"`
	LegalName         string `xml:"account>business>legalName>value"`
	Other             string `xml:"account>business>businessTypeOther>value"`
	BusinessSuspended bool   `xml:"account>business>state>isSuspended>value"`
	Address1          string `xml:"account>business>address>addressLine1>value"`
	Address2          string `xml:"account>business>address>addressLine2>value"`
	City              string `xml:"account>business>address>city>value"`
	Postal            string `xml:"account>business>address>postal>value"`
	Province          string `xml:"account>business>address>province>value"`
	Country           string `xml:"account>business>address>country>value"`
}

func (p profileResult) profile() (any, error) {
	if p.Code == "Failed" && p.Failure == "NoResults" {
		return nil, nil
	}
	if p.Code != "Success" {
		return nil, ErrFlow
	}
	return map[string]any{"user": map[string]any{"displayName": p.DisplayName, "firstname": p.First, "surname": p.Last, "email": p.Email, "isSuspended": p.Suspended, "isManagerDisabled": p.Disabled},
		"institution": map[string]any{"legalName": p.LegalName, "type": p.Type, "businessTypeOther": p.Other, "isSuspended": p.BusinessSuspended, "address": map[string]string{"addressLine1": p.Address1, "addressLine2": p.Address2, "city": p.City, "province": p.Province, "postal": p.Postal, "country": p.Country}}}, nil
}

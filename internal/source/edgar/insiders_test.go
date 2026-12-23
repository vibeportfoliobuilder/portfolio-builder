package edgar

// insiders_test.go - a made-up Form 4: open-market buys and sales kept, grants and option
// exercises dropped, the role read from the relationship, and a 10b5-1 sale marked by the
// checkbox and by a footnote.

import (
	"testing"
	"time"
)

const testForm4 = `<?xml version="1.0"?>
<ownershipDocument>
  <documentType>4</documentType>
  <aff10b5One>0</aff10b5One>
  <issuer><issuerCik>9999902</issuerCik><issuerTradingSymbol>TSTC</issuerTradingSymbol></issuer>
  <reportingOwner>
    <reportingOwnerId><rptOwnerCik>9999990</rptOwnerCik><rptOwnerName>Example Officer A</rptOwnerName></reportingOwnerId>
    <reportingOwnerRelationship><isDirector>1</isDirector><isOfficer>1</isOfficer><officerTitle>Chief Test Officer</officerTitle></reportingOwnerRelationship>
  </reportingOwner>
  <nonDerivativeTable>
    <nonDerivativeTransaction>
      <securityTitle><value>Common Stock</value></securityTitle>
      <transactionDate><value>2028-06-03</value></transactionDate>
      <transactionCoding><transactionFormType>4</transactionFormType><transactionCode>S</transactionCode><footnoteId id="F1"/></transactionCoding>
      <transactionAmounts>
        <transactionShares><value>1,500</value></transactionShares>
        <transactionPricePerShare><value>42.10</value></transactionPricePerShare>
        <transactionAcquiredDisposedCode><value>D</value></transactionAcquiredDisposedCode>
      </transactionAmounts>
      <postTransactionAmounts><sharesOwnedFollowingTransaction><value>10000</value></sharesOwnedFollowingTransaction></postTransactionAmounts>
    </nonDerivativeTransaction>
    <nonDerivativeTransaction>
      <securityTitle><value>Common Stock</value></securityTitle>
      <transactionDate><value>2028-06-04-05:00</value></transactionDate>
      <transactionCoding><transactionCode>P</transactionCode></transactionCoding>
      <transactionAmounts><transactionShares><value>200</value></transactionShares><transactionPricePerShare><value>41</value></transactionPricePerShare></transactionAmounts>
    </nonDerivativeTransaction>
    <nonDerivativeTransaction>
      <securityTitle><value>Common Stock</value></securityTitle>
      <transactionDate><value>2028-06-05</value></transactionDate>
      <transactionCoding><transactionCode>A</transactionCode></transactionCoding>
      <transactionAmounts><transactionShares><value>5000</value></transactionShares></transactionAmounts>
    </nonDerivativeTransaction>
  </nonDerivativeTable>
  <footnotes><footnote id="F1">Sold under a Rule 10b5-1 trading plan adopted on 2028-01-15.</footnote></footnotes>
</ownershipDocument>`

func TestForm4KeepsOpenMarketTradesAndMarksA10b51Sale(t *testing.T) {
	trades, err := ParseForm4([]byte(testForm4), "0009999990-28-000001", "https://example.invalid/f4.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(trades) != 2 {
		t.Fatalf("%+v", trades)
	}
	s, b := trades[0], trades[1]
	if s.Side != "sell" || s.Shares != 1500 || *s.Price != 42.1 || *s.SharesAfter != 10000 || !s.Plan10b51 || s.Date != "2028-06-03" {
		t.Errorf("sale %+v", s)
	}
	if s.Insider != "Example Officer A" || s.Role != "director, officer Chief Test Officer" {
		t.Errorf("who %+v", s)
	}
	if b.Side != "buy" || b.Code != "P" || b.Plan10b51 || b.Date != "2028-06-04" || b.SharesAfter != nil {
		t.Errorf("buy %+v", b)
	}
}

func TestForm4CheckboxMarksEverySale(t *testing.T) {
	doc := `<ownershipDocument><aff10b5One>true</aff10b5One><reportingOwner><reportingOwnerId><rptOwnerName>Example Holder</rptOwnerName></reportingOwnerId>
	<reportingOwnerRelationship><isTenPercentOwner>1</isTenPercentOwner></reportingOwnerRelationship></reportingOwner>
	<nonDerivativeTable><nonDerivativeTransaction><transactionDate><value>2028-07-01</value></transactionDate>
	<transactionCoding><transactionCode>S</transactionCode></transactionCoding><transactionAmounts><transactionShares><value>10</value></transactionShares></transactionAmounts></nonDerivativeTransaction></nonDerivativeTable></ownershipDocument>`
	trades, err := ParseForm4([]byte(doc), "a", "u")
	if err != nil || len(trades) != 1 || !trades[0].Plan10b51 || trades[0].Role != "10% owner" || trades[0].Price != nil {
		t.Fatalf("%+v %v", trades, err)
	}
	if _, err := ParseForm4([]byte("not xml"), "a", "u"); err == nil {
		t.Error("a broken document parsed")
	}
}

func TestForm4sAndTheirXMLAddress(t *testing.T) {
	s := Submissions{CIK: 9999902}
	r := &s.Filings.Recent
	r.Form = []string{"4", "8-K", "4/A", "4"}
	r.FilingDate = []string{"2028-06-05", "2028-06-01", "2028-03-01", "2027-01-10"}
	r.AccessionNumber = []string{"0009999990-28-000003", "0009999902-28-000010", "0009999990-28-000002", "0009999990-27-000001"}
	r.PrimaryDocument = []string{"xslF345X05/f4.xml", "tstc-8k.htm", "xslF345X05/f4a.xml", "f4old.xml"}
	got := s.Form4s(time.Date(2027, 6, 5, 0, 0, 0, 0, time.UTC))
	if len(got) != 2 || got[0].Accession != "0009999990-28-000003" || got[1].Form != "4/A" {
		t.Fatalf("%+v", got)
	}
	if u := Form4XMLURL(got[0]); u != WWWBase+"/Archives/edgar/data/9999902/000999999028000003/f4.xml" {
		t.Errorf("xml url %s", u)
	}
}

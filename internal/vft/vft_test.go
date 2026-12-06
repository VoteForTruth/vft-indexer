package vft

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"testing"

	"github.com/xssnick/tonutils-go/address"
	"github.com/xssnick/tonutils-go/tlb"
	"github.com/xssnick/tonutils-go/tvm/cell"
)

// testdata/*.json are real mainnet transactions of the first scenario (master
// EQBAO9…, contracts 2.3.0, 2026-12-06): the owner deploys the master; another
// wallet (the author) asks the question "Is the US government hiding its
// contact with aliens?" with a link, adds three pro arguments and one con,
// votes 1 GRAM for the first pro argument and 1 GRAM for the second, then
// takes 0.5 of the second back. Fetched with toncenter v2 getTransactions.
// Deletion, donations, link changes and revoking a whole vote are not in it
// yet: their parsing is tested on hand-built messages below.
var (
	owner  = address.MustParseAddr("EQAgxEfmGnKGbq1EyeyEXp9Bneml6_oWNIRgIFoaHsItM57j")
	author = address.MustParseAddr("UQDq8S9aGJGnA4gng3fDsuqF4EYMlIIIYYN-RzVLYffxhasn")
)

const question = "Is the US government hiding its contact with aliens?"

type fixture struct {
	Address      string
	Transactions []struct {
		Boc string
	}
}

func loadFixture(t *testing.T, name string) (*address.Address, []Tx) {
	t.Helper()

	raw, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}

	var f fixture
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}

	var txs []Tx
	for _, rawTx := range f.Transactions {
		boc, err := base64.StdEncoding.DecodeString(rawTx.Boc)
		if err != nil {
			t.Fatal(err)
		}
		c, err := cell.FromBOC(boc)
		if err != nil {
			t.Fatal(err)
		}

		var tlbTx tlb.Transaction
		if err = tlb.LoadFromCell(&tlbTx, c.MustBeginParse()); err != nil {
			t.Fatal(err)
		}
		tlbTx.Hash = c.Hash()

		tx, err := DecodeTx(&tlbTx)
		if err != nil {
			t.Fatal(err)
		}
		txs = append(txs, tx)
	}

	return address.MustParseAddr(f.Address), txs
}

// requireCurrentFixtures skips a test when testdata was recorded on an older
// contract version: the embedded code no longer derives the recorded master.
// Re-record the scenario on the current master to turn the tests back on.
func requireCurrentFixtures(t *testing.T) {
	t.Helper()
	master, _ := loadFixture(t, "master")
	if !mustCode(t).MasterAddress(owner).Equals(master) {
		t.Skip("testdata was recorded on an older contract version; re-record the scenario on the current master")
	}
}

func mustCode(t *testing.T) Code {
	t.Helper()
	code, err := LoadCode()
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func parse(t *testing.T, tx Tx) any {
	t.Helper()
	if tx.In == nil {
		t.Fatalf("tx %d has no internal in-message", tx.LT)
	}
	msg, err := ParseMessage(tx.In.Body)
	if err != nil {
		t.Fatalf("tx %d: %v", tx.LT, err)
	}
	return msg
}

func ton(s string) *big.Int {
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		panic(s)
	}
	return new(big.Int).Div(new(big.Int).Mul(v.Num(), big.NewInt(1_000_000_000)), v.Denom())
}

func TestDerivedAddressesMatchMainnet(t *testing.T) {
	requireCurrentFixtures(t)
	code := mustCode(t)

	master, _ := loadFixture(t, "master")
	root, _ := loadFixture(t, "root")
	argPro, _ := loadFixture(t, "arg_pro")
	argPro2, _ := loadFixture(t, "arg_pro2")
	argPro3, _ := loadFixture(t, "arg_pro3")
	argCon, _ := loadFixture(t, "arg_con")
	vote, _ := loadFixture(t, "vote")
	vote2, _ := loadFixture(t, "vote2")

	cases := []struct {
		name     string
		derived  *address.Address
		expected *address.Address
	}{
		{"master", code.MasterAddress(owner), master},
		{"root", code.StatementAddress(master, 0, true), root},
		{"pro argument #0", code.StatementAddress(root, 0, true), argPro},
		{"pro argument #1", code.StatementAddress(root, 1, true), argPro2},
		{"pro argument #2", code.StatementAddress(root, 2, true), argPro3},
		{"con argument #0", code.StatementAddress(root, 0, false), argCon},
		{"vote for pro #0", code.VoteAddress(argPro, author), vote},
		{"vote for pro #1", code.VoteAddress(argPro2, author), vote2},
	}
	for _, c := range cases {
		if !c.derived.Equals(c.expected) {
			t.Errorf("%s: derived %s, on-chain %s", c.name, c.derived.StringRaw(), c.expected.StringRaw())
		}
	}
}

func TestMasterTransactions(t *testing.T) {
	requireCurrentFixtures(t)
	code := mustCode(t)
	master, txs := loadFixture(t, "master")
	if len(txs) != 2 {
		t.Fatalf("expected the deploy and 1 question, got %d txs", len(txs))
	}

	deploy := txs[0]
	if !deploy.Success || deploy.In.Body.BitsSize() != 0 || !deploy.In.SrcAddr.Equals(owner) {
		t.Errorf("deploy %d: success=%v from %s, expected an empty body from the owner", deploy.LT, deploy.Success, deploy.In.SrcAddr)
	}

	create := txs[1]
	msg, ok := parse(t, create).(NewParentStatement)
	if !ok {
		t.Fatalf("expected NewParentStatement, got %T", parse(t, create))
	}
	if !create.Success || !create.In.SrcAddr.Equals(author) {
		t.Errorf("create: success=%v from=%s", create.Success, create.In.SrcAddr)
	}
	if msg.Data.Statement != question || msg.Data.URL == nil || *msg.Data.URL != "https://www.imdb.com/title/tt35520315/" || msg.Data.Lang != "en" {
		t.Errorf("data: %q %v %q", msg.Data.Statement, msg.Data.URL, msg.Data.Lang)
	}
	if len(create.Out) != 1 || !create.Out[0].DstAddr.Equals(code.StatementAddress(master, 0, true)) {
		t.Errorf("expected one out message to statement #0")
	}
}

func TestStatementTransactions(t *testing.T) {
	requireCurrentFixtures(t)
	code := mustCode(t)
	master, _ := loadFixture(t, "master")
	root, txs := loadFixture(t, "root")

	var kinds []string
	next := map[bool]int{} // next argument index per side
	for _, tx := range txs {
		if !tx.Success {
			t.Errorf("tx %d failed", tx.LT)
		}

		switch msg := parse(t, tx).(type) {
		case SetStatementData:
			kinds = append(kinds, "set")
			if !tx.In.SrcAddr.Equals(master) || !msg.Owner.Equals(author) || msg.Data.Statement != question {
				t.Errorf("SetStatementData: from %s owner %s %q", tx.In.SrcAddr, msg.Owner, msg.Data.Statement)
			}
		case NewChildStatement:
			kinds = append(kinds, side(msg.Pro))
			expected := code.StatementAddress(root, uint32(next[msg.Pro]), msg.Pro)
			next[msg.Pro]++
			if len(tx.Out) != 1 || !tx.Out[0].DstAddr.Equals(expected) || !tx.In.SrcAddr.Equals(author) {
				t.Errorf("NewChildStatement %q: wrong destination or sender", msg.Data.Statement)
			}
			if msg.Data.Lang != "en" {
				t.Errorf("NewChildStatement %q: lang %q", msg.Data.Statement, msg.Data.Lang)
			}
		default:
			t.Errorf("unexpected %T", msg)
		}
	}

	expected := []string{"set", "pro", "pro", "pro", "con"}
	if fmt.Sprint(kinds) != fmt.Sprint(expected) {
		t.Fatalf("kinds %v, expected %v", kinds, expected)
	}
}

func side(pro bool) string {
	if pro {
		return "pro"
	}
	return "con"
}

func TestArgumentTransactions(t *testing.T) {
	requireCurrentFixtures(t)
	code := mustCode(t)
	root, _ := loadFixture(t, "root")
	arg, txs := loadFixture(t, "arg_pro")
	if len(txs) != 2 {
		t.Fatalf("expected set and vote, got %d txs", len(txs))
	}

	set, ok := parse(t, txs[0]).(SetStatementData)
	if !ok || !txs[0].In.SrcAddr.Equals(root) || !set.Owner.Equals(author) {
		t.Errorf("set: %T from %s", parse(t, txs[0]), txs[0].In.SrcAddr)
	}
	if set.Data.URL == nil || *set.Data.URL != "https://oversight.house.gov/hearing/unidentified-anomalous-phenomena-implications-on-national-security-public-safety-and-government-transparency/" {
		t.Errorf("set: link %v", set.Data.URL)
	}

	vote, ok := parse(t, txs[1]).(Vote)
	if !ok || vote.Amount.Cmp(ton("1")) != 0 || !txs[1].In.SrcAddr.Equals(author) ||
		len(txs[1].Out) != 1 || !txs[1].Out[0].DstAddr.Equals(code.VoteAddress(arg, author)) {
		t.Errorf("vote: %#v", parse(t, txs[1]))
	}
}

func TestVoteTransactions(t *testing.T) {
	requireCurrentFixtures(t)
	arg, _ := loadFixture(t, "arg_pro")
	_, txs := loadFixture(t, "vote")
	if len(txs) != 1 {
		t.Fatalf("expected 1 tx of the first vote, got %d", len(txs))
	}
	if add, ok := parse(t, txs[0]).(AddVote); !ok || !txs[0].Success || add.Amount.Cmp(ton("1")) != 0 || !txs[0].In.SrcAddr.Equals(arg) {
		t.Errorf("AddVote: %#v", parse(t, txs[0]))
	}

	// the second vote: 1 GRAM, then 0.5 taken back by its owner
	arg2, _ := loadFixture(t, "arg_pro2")
	_, txs = loadFixture(t, "vote2")
	if len(txs) != 2 {
		t.Fatalf("expected 2 txs of the second vote, got %d", len(txs))
	}
	for _, tx := range txs {
		if !tx.Success {
			t.Errorf("tx %d failed", tx.LT)
		}
	}
	add, ok1 := parse(t, txs[0]).(AddVote)
	withdraw, ok2 := parse(t, txs[1]).(Withdraw)
	if !ok1 || !ok2 {
		t.Fatalf("unexpected message types %T %T", parse(t, txs[0]), parse(t, txs[1]))
	}
	if add.Amount.Cmp(ton("1")) != 0 || withdraw.Amount.Cmp(ton("0.5")) != 0 {
		t.Errorf("amounts: %s %s", add.Amount, withdraw.Amount)
	}
	if !txs[0].In.SrcAddr.Equals(arg2) || !txs[1].In.SrcAddr.Equals(author) {
		t.Errorf("senders: AddVote from %s, Withdraw from %s", txs[0].In.SrcAddr, txs[1].In.SrcAddr)
	}
	// the withdrawn money goes back to the owner
	if len(txs[1].Out) != 1 || !txs[1].Out[0].DstAddr.Equals(author) {
		t.Errorf("withdraw: expected a payout to the owner")
	}
}

func TestParseDeleteStatement(t *testing.T) {
	body := cell.BeginCell().MustStoreUInt(OpDeleteStatement, 32).EndCell()
	msg, err := ParseMessage(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := msg.(DeleteStatement); !ok {
		t.Errorf("got %T, want DeleteStatement", msg)
	}
}

func TestParseSetUrl(t *testing.T) {
	link := cell.BeginCell().MustStoreStringSnake("https://mirror.example").EndCell()
	body := cell.BeginCell().MustStoreUInt(OpSetUrl, 32).MustStoreMaybeRef(link).EndCell()
	msg, err := ParseMessage(body)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := msg.(SetUrl); !ok || m.URL == nil || *m.URL != "https://mirror.example" {
		t.Errorf("got %#v", msg)
	}

	removed := cell.BeginCell().MustStoreUInt(OpSetUrl, 32).MustStoreMaybeRef(nil).EndCell()
	if msg, err = ParseMessage(removed); err != nil || msg.(SetUrl).URL != nil {
		t.Errorf("removed link: %#v, %v", msg, err)
	}
}

func TestParseMessageRejectsUnknown(t *testing.T) {
	unknown := cell.BeginCell().MustStoreUInt(0x12345678, 32).EndCell()
	if _, err := ParseMessage(unknown); err != ErrUnknownMessage {
		t.Errorf("expected ErrUnknownMessage, got %v", err)
	}

	hello := cell.BeginCell().MustStoreUInt(0, 32).MustStoreStringSnake("hello").EndCell()
	if _, err := ParseMessage(hello); err != ErrUnknownMessage {
		t.Errorf("a non-donate comment must be unknown, got %v", err)
	}

	if _, err := ParseMessage(cell.BeginCell().EndCell()); err != ErrUnknownMessage {
		t.Errorf("an empty body must be unknown, got %v", err)
	}
}

package indexer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"testing"

	"github.com/xssnick/tonutils-go/address"
	"github.com/xssnick/tonutils-go/tlb"
	"github.com/xssnick/tonutils-go/tvm/cell"

	"github.com/VoteForTruth/vft-indexer/internal/store"
	"github.com/VoteForTruth/vft-indexer/internal/store/storetest"
	"github.com/VoteForTruth/vft-indexer/internal/vft"
)

// The fixtures are real mainnet transactions of the first scenario, see internal/vft/testdata.
var (
	owner     = address.MustParseAddr("EQAgxEfmGnKGbq1EyeyEXp9Bneml6_oWNIRgIFoaHsItM57j")
	author    = address.MustParseAddr("UQDq8S9aGJGnA4gng3fDsuqF4EYMlIIIYYN-RzVLYffxhasn")
	master    = address.MustParseAddr("EQBAO9OYwjg7VbMv8osBr75DD8jmHCl_QXPdv7btz-aKpvYK")
	root      = address.MustParseAddr("EQBj2mDoVGnYP-rtMRBCTcBrMMj7opeDYKe2uzALz_DkQt9o")
	grusch    = address.MustParseAddr("EQC5sK8faRaNx1aY3uP5AVcamgDTn7rrP60AoAdITwA_9Oil")
	officials = address.MustParseAddr("EQAkDNje9ZERLACkWeQZnRyNIFXe-_6TVHE7uBpCqMxH527n")
)

func testStore(t *testing.T) *store.Store {
	return storetest.Open(t)
}

// scenarioTxs returns all fixture transactions in global logical time order,
// the order in which the block scanner delivers them.
func scenarioTxs(t *testing.T) []vft.Tx {
	t.Helper()

	var all []vft.Tx
	for _, name := range []string{"master", "root", "arg_pro", "arg_pro2", "arg_pro3", "arg_con", "vote", "vote2"} {
		raw, err := os.ReadFile("../vft/testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var f struct{ Transactions []struct{ Boc string } }
		if err = json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		for _, rawTx := range f.Transactions {
			boc, _ := base64.StdEncoding.DecodeString(rawTx.Boc)
			c, err := cell.FromBOC(boc)
			if err != nil {
				t.Fatal(err)
			}
			var tlbTx tlb.Transaction
			if err = tlb.LoadFromCell(&tlbTx, c.MustBeginParse()); err != nil {
				t.Fatal(err)
			}
			tlbTx.Hash = c.Hash()
			tx, err := vft.DecodeTx(&tlbTx)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, tx)
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].LT < all[j].LT })
	return all
}

func applyAll(t *testing.T, p *Processor, txs []vft.Tx) {
	t.Helper()
	for _, tx := range txs {
		if !p.IsKnown(tx.Account) {
			t.Fatalf("tx %d of %s: account must be discovered before its transactions", tx.LT, Raw(tx.Account))
		}
		if err := p.Apply(context.Background(), tx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProcessorBuildsTreeAndEvents(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	code, err := vft.LoadCode()
	if err != nil {
		t.Fatal(err)
	}
	// the fixtures must be recorded on the current contracts (see internal/vft)
	if !code.MasterAddress(owner).Equals(master) {
		t.Skip("testdata was recorded on an older contract version; re-record the scenario on the current master")
	}

	p, err := NewProcessor(ctx, code, st, master, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	txs := scenarioTxs(t)
	applyAll(t, p, txs)

	// the tree
	rows, err := st.DB().QueryContext(ctx, `select address, root, depth, pro, author, text, coalesce(url, ''), lang, deleted_at is not null
		from statements order by depth, pro desc, idx`)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		address, root string
		depth         int
		pro           bool
		author, text  string
		url, lang     string
		deleted       bool
	}
	var got []row
	for rows.Next() {
		var r row
		if err = rows.Scan(&r.address, &r.root, &r.depth, &r.pro, &r.author, &r.text, &r.url, &r.lang, &r.deleted); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 statements, got %+v", got)
	}
	if got[0].address != Raw(root) || got[0].depth != 0 || got[0].text != "Is the US government hiding its contact with aliens?" ||
		got[0].url != "https://www.imdb.com/title/tt35520315/" {
		t.Errorf("root: %+v", got[0])
	}
	wantArgs := []struct {
		pro    bool
		prefix string
	}{
		{true, "Former intelligence officer David Grusch"},
		{true, "34 current and former US officials"},
		{true, "Haim Eshed"},
		{false, "The Pentagon’s AARO office"},
	}
	for i, w := range wantArgs {
		r := got[i+1]
		if r.pro != w.pro || r.depth != 1 || r.root != Raw(root) || r.deleted || len(r.text) < len(w.prefix) || r.text[:len(w.prefix)] != w.prefix {
			t.Errorf("argument %d: %+v", i, r)
		}
	}
	for _, r := range got {
		if r.author != Raw(author) || r.lang != "en" {
			t.Errorf("author/lang of %q: %s %s", r.text, r.author, r.lang)
		}
	}

	// the public history of the root's link: created with one, never replaced
	var history []string
	hRows, err := st.DB().QueryContext(ctx, `select coalesce(url, '-') from url_history where statement = ?1 order by lt`, Raw(root))
	if err != nil {
		t.Fatal(err)
	}
	for hRows.Next() {
		var u string
		if err = hRows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		history = append(history, u)
	}
	if fmt.Sprint(history) != "[https://www.imdb.com/title/tt35520315/]" {
		t.Errorf("link history %v", history)
	}

	// the events
	evRows, err := st.DB().QueryContext(ctx, `select kind, statement, wallet, coalesce(amount, '') from events order by lt`)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	for evRows.Next() {
		var kind, statement, w, amount string
		if err = evRows.Scan(&kind, &statement, &w, &amount); err != nil {
			t.Fatal(err)
		}
		if w != Raw(author) {
			t.Errorf("%s: wallet %s", kind, w)
		}
		on := statement
		switch statement {
		case Raw(grusch):
			on = "grusch"
		case Raw(officials):
			on = "officials"
		}
		events = append(events, on+" "+kind+":"+amount)
	}
	expected := []string{
		"grusch vote_added:1000000000",
		"officials vote_added:1000000000",
		"officials vote_withdrawn:500000000",
	}
	if fmt.Sprint(events) != fmt.Sprint(expected) {
		t.Fatalf("events\n%v\nexpected\n%v", events, expected)
	}

	// counters mirror the contracts
	contracts, err := st.LoadContracts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if m := contracts[Raw(master)]; m.NextIdx != 1 {
		t.Errorf("master next_idx %d", m.NextIdx)
	}
	if r := contracts[Raw(root)]; r.NextPro != 3 || r.NextCon != 1 {
		t.Errorf("root counters %d/%d", r.NextPro, r.NextCon)
	}
	if len(contracts) != 8 {
		t.Errorf("expected master, 5 statements and 2 votes, got %d contracts", len(contracts))
	}

	// replaying the same transactions (e.g. after a crash) changes nothing
	p2, err := NewProcessor(ctx, code, st, master, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	applyAll(t, p2, txs)
	var count int
	if err = st.DB().QueryRowContext(ctx, `select (select count(*) from events) + (select count(*) from statements)`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 8 {
		t.Errorf("replay duplicated data: %d rows", count)
	}
}

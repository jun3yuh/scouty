package deals

import "testing"

func TestPricesFromTitle(t *testing.T) {
	cases := []struct {
		title       string
		price, list float64
	}{
		{"Ryobi USB Rechargeable Tire Inflator (Tool Only) $29.85 + Free S&H", 29.85, 0},
		{"[RAM] G.Skill Flare X5 32GB DDR5 6000 - $79.99 ($109.99 - $30)", 79.99, 109.99},
		{"Samsung 990 Pro 2TB $149.99 (was $189.99)", 149.99, 189.99},
		{"LG 27\" monitor $1,099 MSRP $1,499", 1099, 1499},
		{"Free game this week", 0, 0},
		{"Thing $50 ($40 coupon)", 50, 0}, // paren amount lower than price is not a list price
		// "$X off" is a discount, never the price (real titles, 2026-12-09).
		{"They’re back! AirPods Pro 3 at $100 off, AirPods 5 at $89 low – Holiday shipping starting to slip", 89, 0},
		{"Back in-stock with holiday delivery: New Silver (RED) AirPods Max 2 at $100 off", 0, 0},
		// Amounts tied to a trade-in, credit, gift card or rewards are skipped; nothing left = no
		// price (real Galaxy Watch title). Any other amount in the title still counts.
		{"Galaxy Watch 9/Ultra 2: Up to $250 off w/ trade, $100 store credit, more", 0, 0},
		{"Pixel 11 Pro $899 with trade-in", 0, 0},
		{"$100 credit with Galaxy Tab S11 preorder", 0, 0},
		{"AirPods $169 + $20 Best Buy rewards", 169, 0},
		{"Nintendo Switch 2 bundle $449 + $50 gift card", 449, 0},
		{"Get a $50 Amazon gift card with Kindle Scribe at $399", 399, 0},
		// The word can also come right before the amount, joined only by "up to", "of", "worth"
		// or "for". Other words in between mean the amount is a real price.
		{"Galaxy S26 trade-in credit up to $800, more", 0, 0},
		{"Kindle Scribe with gift card worth $50 at $399", 399, 0},
		{"Trade-in deal: iPhone 16 $699", 699, 0},
		{"gift card of at least $25 with iPad $299", 299, 0},
		{"Galaxy S26 Ultra preorders: trade-in credit as much as $900", 0, 0},
		{"Free Disney+ gift card valued at $100 with select Roku TVs", 0, 0},
		{"Apple Store gift card a $100 value with Mac purchase", 0, 0},
		{"Sam's Club Plus membership plus gift card an $80 value", 0, 0},
		{"Apple Store gift card bonus $100 with Mac Studio", 0, 0},
		{"Galaxy Buds 4 preorder: Samsung credit free $50 included", 0, 0},
		{"Galaxy Z Fold 8 $1,799 plus trade-in credit", 1799, 0}, // "plus"/"and" end the after-amount match
		{"trade-in credit for a $799 iPhone", 799, 0},           // "for" doesn't link
		// Linking words chain, and a normal price elsewhere in the title is kept.
		{"Galaxy Z Fold 8 $1,799 + trade-in credit as much as $1,000 and Best Buy rewards a bonus $20", 1799, 0},
		// "($X off)" adds to the price; "$P at N% off" / "$P (N% off)" divides (real 9to5Toys titles).
		{"The palm-sized 2nd-Gen Bose SoundLink Micro Bluetooth speaker just hit a new $59 low ($70 off)", 59, 129},
		{"Refresh your Apple Magic Mouse while it’s $63 at 37% off (Best price ever)", 63, 100},
		{"Drop Acer’s USB-C card reader in your tech bin for just $10 (23% off)", 10, 12.99},
		{"12 Days of Gaming – Day 3: Deals from $3, SAROS at 57% off, more", 3, 0}, // the percent is another item's
		{"Costco Members: Extra Savings on Select Apparel $15 Off when you Buy 3+ + Free S&H", 0, 0},
		{"Apple Watch Series 12 all-time lows at $100 off starting to sell out, deals from $299", 299, 0},
	}
	for _, c := range cases {
		p, l := PricesFromTitle(c.title)
		if p != c.price || l != c.list {
			t.Errorf("%q: got %v/%v want %v/%v", c.title, p, l, c.price, c.list)
		}
	}
}

func TestWatchMatch(t *testing.T) {
	ram := WatchItem{Name: "RAM", Keywords: []string{"ddr5", "ram"}, Exclude: []string{"dodge"}, MinPrice: 30, MaxPrice: 200}
	hdd := WatchItem{Name: "HDD", Keywords: []string{"sata hdd", "hard drive"}, Exclude: []string{"external"}}
	cases := []struct {
		w    WatchItem
		d    Deal
		want bool
	}{
		{ram, Deal{Title: "Corsair Vengeance 32GB DDR5 6000", Price: 89}, true},
		{ram, Deal{Title: "Corsair Vengeance 32GB DDR5 6000", Price: 250}, false}, // over max
		{ram, Deal{Title: "Corsair Vengeance 32GB DDR5 6000", Price: 10}, false},  // under min
		{ram, Deal{Title: "Corsair Vengeance 32GB DDR5 6000"}, false},             // unknown price, has limits
		{ram, Deal{Title: "Instagram program 50% off", Price: 50}, false},         // "ram" is a word, not a substring
		{ram, Deal{Title: "Dodge Ram floor mats", Price: 60}, false},              // excluded
		{hdd, Deal{Title: "WD Red Plus 8TB NAS SATA HDD", Price: 140}, true},
		{hdd, Deal{Title: "Seagate 8TB External Hard Drive", Price: 120}, false},
		{hdd, Deal{Title: "Seagate 8TB Hard Drive"}, true}, // no limits: unknown price is fine
	}
	for _, c := range cases {
		if got := c.w.Match(c.d); got != c.want {
			t.Errorf("%s / %q $%v: got %v want %v", c.w.Name, c.d.Title, c.d.Price, got, c.want)
		}
	}
	l := WatchList{Items: []WatchItem{{Name: "muted", Keywords: []string{"ddr5"}, Muted: true}, ram}}
	if w, ok := l.FirstMatch(Deal{Title: "DDR5 kit", Price: 50}); !ok || w.Name != "RAM" {
		t.Errorf("muted item should be skipped, got %v %v", w.Name, ok)
	}
}

func TestScore(t *testing.T) {
	r := DefaultRules
	real := Deal{Title: "SSD", Price: 60, ListPrice: 120, Votes: 30}
	Score(&real, 60, r) // matches the 90-day low
	fake := Deal{Title: "SSD 40% off", Price: 72, ListPrice: 120, Votes: 30}
	Score(&fake, 60, r) // was $60 recently: claimed discount is fake
	if !real.Lowest90 || real.FakeSale {
		t.Errorf("real: %+v", real)
	}
	if !fake.FakeSale || fake.Score >= real.Score {
		t.Errorf("fake sale should sink: real %d fake %d (%+v)", real.Score, fake.Score, fake)
	}
	first := Deal{Title: "SSD", Price: 60, ListPrice: 120}
	Score(&first, 0, r)
	if first.Lowest90 || first.FakeSale || first.Score <= 0 {
		t.Errorf("first sighting: %+v", first)
	}
	pe := Deal{Title: "LG OLED TV", Price: 99, ListPrice: 1999}
	Score(&pe, 0, r)
	if !pe.PriceError {
		t.Errorf("95%% off $1999 should flag a price error: %+v", pe)
	}
	pe2 := Deal{Title: "Possible price error: Lenovo laptop $199", Price: 199}
	Score(&pe2, 0, r)
	small := Deal{Title: "USB cable", Price: 2, ListPrice: 10}
	Score(&small, 0, r)
	if !pe2.PriceError || small.PriceError {
		t.Errorf("price error words / small items: %v %v", pe2.PriceError, small.PriceError)
	}
	if real.Score < 0 || real.Score > 100 {
		t.Errorf("score out of range: %d", real.Score)
	}
}

func TestCleanURL(t *testing.T) {
	cases := map[string]string{
		"https://www.amazon.com/Samsung-990-PRO/dp/B0BHJJ9Y77/ref=sr_1_1?tag=foo-20&th=1&psc=1": "https://www.amazon.com/dp/B0BHJJ9Y77",
		"https://go.redirectingat.com/?id=1x2&url=https%3A%2F%2Fwww.bestbuy.com%2Fsite%2F123.p%3FskuId%3D123%26irclickid%3Dabc": "https://www.bestbuy.com/site/123.p?skuId=123",
		"https://click.linksynergy.com/deeplink?id=x&mid=1&murl=https%3A%2F%2Fwww.newegg.com%2Fp%2FN82E1%3Futm_source%3Dx":    "https://www.newegg.com/p/N82E1",
		"https://www.ebay.com/itm/358456698679?_trkparms=5373%3A0%7C5374%3AFeatured":                                        "https://www.ebay.com/itm/358456698679",
		"https://slickdeals.net/f/20493948-ryobi-inflator?utm_source=rss&utm_content=fp&utm_medium=RSS2":                    "https://slickdeals.net/f/20493948-ryobi-inflator",
		"not a url": "not a url",
	}
	for in, want := range cases {
		if got := CleanURL(in); got != want {
			t.Errorf("CleanURL(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestCategorizeAndKey(t *testing.T) {
	cats := []Category{
		{Name: "PC parts", Keywords: []string{"ssd", "ddr5", "gpu"}, Hints: []string{"computer"}},
		{Name: "Tools", Keywords: []string{"drill"}, Hints: []string{"tools"}},
	}
	got := Categorize(Deal{Title: "Ryobi tire inflator", Category: "Automotive Tools"}, cats)
	if len(got) != 1 || got[0] != "Tools" {
		t.Errorf("hint: %v", got)
	}
	if got := Categorize(Deal{Title: "Photo prints"}, cats); len(got) != 0 {
		t.Errorf("none: %v", got)
	}
	a := ProductKey("Samsung 990 Pro 2TB NVMe SSD $149.99 + Free Shipping")
	b := ProductKey("Samsung 990 Pro 2TB NVMe SSD $139.99")
	if a != b || a == "" {
		t.Errorf("keys should match across prices: %q vs %q", a, b)
	}
}

// The shipped watch list, against titles seen live on 2026-12-09.
func TestDefaultWatchList(t *testing.T) {
	l, err := LoadWatchList(t.TempDir()+"/w.yaml", "../watchlist.default.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"HP EliteBook 840 G8 i5-1145G7 16GB RAM 256GB SSD Windows 11 Pro":                       "",
		"Acer Swift 16 AI 16\" Intel Core Ultra X7 358H 16GB RAM 1TB SSD Refurbished":             "",
		"Dell Inspiron Plus 16\" FHD+ Touch Intel Ultra 9 288V 32GB 1TB SSD W11H":                 "",
		"HP/Samsung PM1643a 3.84TB MZILT3T8HBLS SAS 12Gb/s 3D TLC 2.5\" SSD":                      "",
		"Samsung 990 PRO 2TB PCIe 4.0 NVMe M.2 SSD":                                               "SSDs",
		"Seagate 14TB Exos X14 7200RPM SATA 6Gb/s 256MB 3.5\" Enterprise HDD":                     "SATA HDDs",
		"WD 8TB Elements External Hard Drive":                                                     "",
		"Corsair Vengeance 32GB (2x16GB) DDR5 6000 Desktop Memory":                                "RAM sticks",
		"Lenovo Legion Gaming PC Ryzen 7 32GB DDR5 1TB SSD":                                       "",
		"2024 Dodge Ram 1500 floor mats":                                                          "",
	}
	for title, item := range want {
		w, ok := l.FirstMatch(Deal{Title: title, Price: 100})
		if (item == "" && ok) || (item != "" && w.Name != item) {
			t.Errorf("%q: matched %q, want %q", title, w.Name, item)
		}
	}
}

func TestListFromText(t *testing.T) {
	cases := []struct {
		price float64
		text  string
		title bool
		want  float64
	}{
		{120, "This dumbbell set is $70 off at Walmart.", false, 190},
		{26, "Save $14 on this game", false, 40},
		{30, "Fsolis kit was $45, now $30", false, 45},
		{63, "Magic Mouse 37% off (Best price ever)", true, 100},
		{63, "37% off the list price", false, 0}, // percent only trusted in titles
		{0, "$70 off", false, 0},
		{100, "REI Past Season Deals: Up to 82% off + free shipping w/ $100", true, 0}, // seen live 2026-12-09
	}
	for _, c := range cases {
		if got := ListFromText(c.price, c.text, c.title); got != c.want {
			t.Errorf("%q: got %v want %v", c.text, got, c.want)
		}
	}
}

func TestMerge(t *testing.T) {
	in := []Deal{
		{Source: "Slickdeals", ID: "1", Title: "Ransom Notes Word Magnet Party Game $26", Price: 26, Votes: 30, Store: "amazon.com",
			URL: "https://slickdeals.net/f/1", PageURL: "https://slickdeals.net/f/1"},
		{Source: "DealNews", ID: "2", Title: "Ransom Notes The Ridiculous Word Magnet Party Game for $26 + free shipping w/ Prime", Price: 26, ListPrice: 40,
			Store: "Amazon", URL: "https://www.dealnews.com/2.html", PageURL: "https://www.dealnews.com/2.html"},
		{Source: "Ben's Bargains", ID: "3", Title: "Ransom Notes Party Game $26 at Amazon", Price: 26, Store: "Amazon",
			URL: "https://www.amazon.com/dp/B0ABCDEFGH", PageURL: "https://bensbargains.com/bargain/x-3/"},
		{Source: "DealNews", ID: "4", Title: "Ransom Notes Party Game Expansion for $26", Price: 26, Store: "Target", URL: "u4", PageURL: "u4"}, // other store
		{Source: "9to5Toys", ID: "5", Title: "Samsung 990 Pro 2TB NVMe SSD $150", Price: 150, URL: "https://www.amazon.com/dp/B0BHJJ9Y77", PageURL: "p5"},
		{Source: "eBay", ID: "6", Title: "Samsung 990 PRO 2TB M.2 internal drive", Price: 155, URL: "https://www.amazon.com/dp/B0BHJJ9Y77", PageURL: "p6"}, // same store link
		{Source: "9to5Toys", ID: "7", Title: "Samsung 990 Pro 1TB NVMe SSD $150", Price: 150, URL: "x7", PageURL: "x7"}, // same source as 5: never merged with it
	}
	out := Merge(in)
	if len(out) != 4 {
		for _, d := range out {
			t.Logf("%s %v", d.Title, d.Sites)
		}
		t.Fatalf("got %d groups, want 4", len(out))
	}
	g := out[0]
	if g.Source != "Slickdeals" || len(g.Sites) != 3 || g.Sites[0] != "Slickdeals" || len(g.Others) != 2 || len(g.UIDs) != 3 || len(g.Keys) != 3 {
		t.Errorf("game group: %+v", g)
	}
	if g.ListPrice != 40 || g.URL != "https://www.amazon.com/dp/B0ABCDEFGH" {
		t.Errorf("game group should take the list price and the real store link: %v %q", g.ListPrice, g.URL)
	}
	if out[1].ID != "4" || len(out[1].Sites) != 0 {
		t.Errorf("a different store should stay apart: %+v", out[1])
	}
	if len(out[2].Sites) != 2 || len(out[3].Sites) != 0 {
		t.Errorf("SSD by store link: %+v / %+v", out[2].Sites, out[3].Sites)
	}
	r := DefaultRules
	single, multi := Deal{Title: "x", Price: 10}, Deal{Title: "x", Price: 10, Sites: []string{"a", "b", "c", "d"}}
	Score(&single, 0, r)
	Score(&multi, 0, r)
	if multi.Score-single.Score != 2*r.SitePoints {
		t.Errorf("site points: %d vs %d", multi.Score, single.Score)
	}
}

func TestCleanNestedReturn(t *testing.T) {
	in := "https://www.ojrq.net/p/?return=https%3A%2F%2Fbestbuycreators.7tiv.net%2Fc%2F395630%2F2186093%2F28102%3FsubId1%3D500446603%26u%3Dhttps%253A%252F%252Fwww.bestbuy.com%252Fproduct%252Fx%252FJJGCQ8K4V9"
	if got := CleanURL(in); got != "https://www.bestbuy.com/product/x/JJGCQ8K4V9" {
		t.Errorf("got %q", got)
	}
}

// Seen live 2026-12-09: a chatty 9to5Toys title and a short DealNews one, same price.
func TestMergeChattyTitle(t *testing.T) {
	out := Merge([]Deal{
		{Source: "9to5Toys", ID: "1", Title: "Expand holiday décor or stuff stockings with LEGO’s Up-Scaled Santa Minifigure at $36", Price: 36},
		{Source: "DealNews", ID: "2", Title: "LEGO Up-Scaled Santa Minifigure 761-Piece Set for $36 + free shipping", Price: 36, Store: "Amazon"},
		{Source: "DealCatcher", ID: "3", Title: "Amazon - LEGO Star Wars Minifigure Pack $36", Price: 36, Store: "Amazon"}, // shares only "lego minifigure"
	})
	if len(out) != 2 || len(out[0].Sites) != 2 || out[0].Source != "DealNews" {
		t.Errorf("got %d entries, first %+v", len(out), out[0])
	}
}

func TestEditorPickCredit(t *testing.T) {
	r := DefaultRules
	none := Deal{Title: "x", Price: 50, ListPrice: 80}
	editor := Deal{Title: "x", Price: 50, ListPrice: 80, EditorPick: true}
	modest := Deal{Title: "x", Price: 50, ListPrice: 80, Votes: 10}
	hot := Deal{Title: "x", Price: 50, ListPrice: 80, Votes: 40}
	hotEditor := Deal{Title: "x", Price: 50, ListPrice: 80, Votes: 40, EditorPick: true}
	for _, d := range []*Deal{&none, &editor, &modest, &hot, &hotEditor} {
		Score(d, 0, r)
	}
	if editor.Score != modest.Score || editor.Score-none.Score != 12 {
		t.Errorf("editor pick should equal 10 votes (+12): none %d editor %d modest %d", none.Score, editor.Score, modest.Score)
	}
	if hot.Score <= editor.Score || hotEditor.Score != hot.Score {
		t.Errorf("highly voted deals must still lead: hot %d editor %d hotEditor %d", hot.Score, editor.Score, hotEditor.Score)
	}
	m := Merge([]Deal{{Source: "Slickdeals", ID: "1", Title: "Same Thing Deal", Price: 9, Votes: 2}, {Source: "DealNews", ID: "2", Title: "Same Thing Deal", Price: 9, EditorPick: true}})
	if len(m) != 1 || !m[0].EditorPick || m[0].Votes != 2 {
		t.Errorf("merge should keep the editor pick: %+v", m)
	}
}

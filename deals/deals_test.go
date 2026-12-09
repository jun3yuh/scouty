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

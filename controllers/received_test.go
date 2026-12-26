package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/models"
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func wishAction(t *testing.T, handler gin.HandlerFunc, method string, wishID, userID uuid.UUID, query, body string) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: handler, method: method, path: "/api/wishes/" + wishID.String() + query, body: body, params: gin.Params{{Key: "wish_id", Value: wishID.String()}}}, authHeader(t, userID, false))
}

func gotWish(t *testing.T, wishID, userID uuid.UUID) {
	t.Helper()
	if w := wishAction(t, GotWish, "POST", wishID, userID, "", ""); w.Code != 200 {
		t.Fatalf("got-it = %d %s, want 200", w.Code, w.Body.String())
	}
}

func afterOccasion(t *testing.T, wishlistID, userID uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: AfterOccasion, method: "POST", body: body, params: gin.Params{{Key: "wishlist_id", Value: wishlistID.String()}}}, authHeader(t, userID, false))
}

type givenGifts struct {
	Given      []models.ArchivedClaimObject `json:"given"`
	Unanswered []models.ArchivedClaimObject `json:"unanswered"`
}

func givenGiftsOf(t *testing.T, userID uuid.UUID) givenGifts {
	t.Helper()
	w := wishTestSend(t, wishTestReq{handler: GetGivenGifts, method: "GET"}, authHeader(t, userID, false))
	if w.Code != 200 {
		t.Fatalf("given gifts = %d %s, want 200", w.Code, w.Body.String())
	}
	var gifts givenGifts
	if err := json.Unmarshal(w.Body.Bytes(), &gifts); err != nil {
		t.Fatal(err)
	}
	return gifts
}

func receivedWishesOf(t *testing.T, userID uuid.UUID) (wishes []models.ReceivedWishObject, body string) {
	t.Helper()
	w := wishTestSend(t, wishTestReq{handler: GetReceivedWishes, method: "GET"}, authHeader(t, userID, false))
	if w.Code != 200 {
		t.Fatalf("received wishes = %d %s, want 200", w.Code, w.Body.String())
	}
	var answer struct {
		Wishes []models.ReceivedWishObject `json:"wishes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	return answer.Wishes, w.Body.String()
}

// captureWantedAgain turns e-mail on and records who would be told that a wish
// is wanted again.
func captureWantedAgain(t *testing.T) chan map[uuid.UUID][]uuid.UUID {
	t.Helper()
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	told := make(chan map[uuid.UUID][]uuid.UUID, 4)
	original := wishWantedAgainNotifier
	t.Cleanup(func() { wishWantedAgainNotifier = original })
	wishWantedAgainNotifier = func(buyers map[uuid.UUID][]uuid.UUID) { told <- buyers }
	return told
}

var (
	uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timePattern = regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+(Z|[+-]\d\d:\d\d)`)
)

// anonymous is an answer without the IDs, times and generated names that
// differ between any two runs, so what is left can be compared.
func anonymous(body string, users ...models.User) string {
	body = timePattern.ReplaceAllString(uuidPattern.ReplaceAllString(body, "ID"), "TIME")
	for i, user := range users {
		for _, name := range []string{user.FirstName, user.LastName} {
			body = strings.ReplaceAll(body, name, fmt.Sprintf("USER%d", i))
		}
	}
	return body
}

// Everything the owner can do here answers the same for a claimed and an
// unclaimed wish.
func TestOwnerLearnsNothingAboutClaims(t *testing.T) {
	restoreConfig(t)
	run := func(claimed bool) []string {
		setupControllersDB(t)
		owner, claimant, wishlist, wish := claimSetup(t)
		setWishQuantityForTest(t, wish.ID, 2)
		other := createTestWish(t, owner.ID, wishlist.ID)
		for _, id := range []uuid.UUID{wish.ID, other.ID} {
			if err := database.Instance.Model(&models.Wish{}).Where("wishes.id = ?", id).Update("name", map[bool]string{true: "First wish", false: "Second wish"}[id == wish.ID]).Error; err != nil {
				t.Fatal(err)
			}
		}
		claim := func() {
			if claimed {
				if w := claimUnits(t, wish, wishlist, claimant.ID, 1); w.Code != 201 {
					t.Fatalf("claim = %d %s", w.Code, w.Body.String())
				}
			}
		}
		answers := []string{}
		record := func(w *httptest.ResponseRecorder) {
			if w.Code != 200 {
				t.Fatalf("answer = %d %s, want 200", w.Code, w.Body.String())
			}
			answers = append(answers, anonymous(w.Body.String(), owner, claimant))
		}
		received := func() {
			_, body := receivedWishesOf(t, owner.ID)
			answers = append(answers, anonymous(body, owner, claimant))
		}
		list := func() {
			record(wishTestSend(t, wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String()}, authHeader(t, owner.ID, false)))
		}
		claim()
		record(wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "?wishlist="+wishlist.ID.String(), ""))
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", ""))
		received()
		record(wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":true}`))
		list()
		record(afterOccasion(t, wishlist.ID, owner.ID, fmt.Sprintf(`{"got":[%q],"still_want":[%q]}`, wish.ID, other.ID)))
		received()
		record(wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":false}`))
		list()
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", ""))
		record(wishAction(t, DeleteReceivedWish, "DELETE", wish.ID, owner.ID, "", ""))
		received()
		return answers
	}
	claimed, unclaimed := run(true), run(false)
	for i := range claimed {
		if claimed[i] != unclaimed[i] {
			t.Errorf("answer %d differs:\nclaimed:   %s\nunclaimed: %s", i, claimed[i], unclaimed[i])
		}
	}
}

// Which of a buyer's claims become given gifts, and which are asked about.
func TestGivenGiftsByProgress(t *testing.T) {
	cases := []struct {
		progress  string
		got       bool
		wantGiven bool
	}{
		{"given", true, true}, {"bought", true, true}, {"planned", true, false},
		{"given", false, true}, {"bought", false, false}, {"planned", false, false},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s got=%v", c.progress, c.got), func(t *testing.T) {
			setupControllersDB(t)
			told := captureWantedAgain(t)
			owner, buyer, wishlist, wish := claimSetup(t)
			claimUnits(t, wish, wishlist, buyer.ID, 1)
			if w := patchPlan(t, wish.ID, buyer.ID, fmt.Sprintf(`{"progress":%q,"note":"Blue one"}`, c.progress)); w.Code != 200 {
				t.Fatalf("plan = %d %s", w.Code, w.Body.String())
			}
			handler := StillWantWish
			if c.got {
				handler = GotWish
			}
			if w := wishAction(t, handler, "POST", wish.ID, owner.ID, "", ""); w.Code != 200 {
				t.Fatalf("answer = %d %s", w.Code, w.Body.String())
			}

			gifts := givenGiftsOf(t, buyer.ID)
			list := gifts.Unanswered
			if c.wantGiven {
				list = gifts.Given
			}
			if len(gifts.Given)+len(gifts.Unanswered) != 1 || len(list) != 1 {
				t.Fatalf("gifts = %+v, want it given: %v", gifts, c.wantGiven)
			}
			gift := list[0]
			if gift.Wish.Name != wish.Name || gift.Wish.Owner.ID != owner.ID || gift.Wish.WishClaim[0].Plan.Note != "Blue one" || gift.ArchivedAt.IsZero() {
				t.Errorf("gift = %+v", gift)
			}
			if c.got != (gift.Wishlist == nil) {
				t.Errorf("wishlist = %+v, want a link only when the wish can be claimed again", gift.Wishlist)
			}
			if c.got {
				select {
				case <-told:
					t.Error("someone was e-mailed about a received wish")
				case <-time.After(20 * time.Millisecond):
				}
			} else if buyers := <-told; len(buyers[wish.ID]) != 1 || buyers[wish.ID][0] != buyer.ID {
				t.Errorf("told = %v, want the buyer once", buyers)
			}
		})
	}
}

func TestAnswerForArchivedClaim(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	gotWish(t, wish.ID, owner.ID)
	claimID := givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID
	answer := func(handler gin.HandlerFunc, userID uuid.UUID) int {
		return wishTestSend(t, wishTestReq{handler: handler, method: "POST", params: gin.Params{{Key: "claim_id", Value: claimID.String()}}}, authHeader(t, userID, false)).Code
	}

	if code := answer(ConfirmGivenGift, owner.ID); code != 400 {
		t.Errorf("the owner answering = %d, want 400", code)
	}
	if code := answer(ConfirmGivenGift, buyer.ID); code != 200 {
		t.Errorf("I gave this = %d, want 200", code)
	}
	if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Given) != 1 || len(gifts.Unanswered) != 0 {
		t.Errorf("gifts = %+v, want it given", gifts)
	}
	if code := answer(RemoveGivenGift, buyer.ID); code != 200 {
		t.Errorf("remove = %d, want 200", code)
	}
	if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Given)+len(gifts.Unanswered) != 0 {
		t.Errorf("gifts = %+v, want none", gifts)
	}
	if code := answer(RemoveGivenGift, buyer.ID); code != 400 {
		t.Errorf("removing it twice = %d, want 400", code)
	}
}

// The wish's later life stays out of the history: its new name, its deletion
// and that of its list. A co-buyer who shares no list any more is hidden.
func TestGivenGiftsKeepWhatWasGiven(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	partner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, partner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	claims, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatal(err)
	}
	open := true
	if err := database.UpdateWishClaim(wish.ID, buyer.ID, nil, &open); err != nil {
		t.Fatal(err)
	}
	if err := database.JoinWishClaim(wish.ID, claims[0].ID, partner.ID, nil); err != nil {
		t.Fatal(err)
	}
	patchPlan(t, wish.ID, buyer.ID, `{"progress":"bought"}`)
	gotWish(t, wish.ID, owner.ID)
	if people := givenGiftsOf(t, buyer.ID).Given[0].Wish.WishClaim[0].Participants; len(people) != 2 || people[1].FirstName != partner.FirstName {
		t.Errorf("people = %+v, want the partner named", people)
	}

	if w := wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":false}`); w.Code != 200 {
		t.Fatalf("put back = %d %s", w.Code, w.Body.String())
	}
	if w := wishAction(t, APIUpdateWish, "POST", wish.ID, owner.ID, "?wishlist="+wishlist.ID.String(), `{"name":"A secret new name","quantity":1}`); w.Code != 201 {
		t.Fatalf("update = %d %s", w.Code, w.Body.String())
	}
	wishlist.Enabled = false
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatal(err)
	}
	given := givenGiftsOf(t, buyer.ID).Given
	if len(given) != 1 || given[0].Wish.Name != wish.Name {
		t.Fatalf("given = %+v, want the gift under its old name", given)
	}
	if people := given[0].Wish.WishClaim[0].Participants; len(people) != 2 || people[1].FirstName != "Hidden" || people[1].ID != uuid.Nil {
		t.Errorf("people = %+v, want the partner hidden", people)
	}
}

func TestPutBackRestoresTheClaimOnlyOnUndo(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	patchPlan(t, wish.ID, buyer.ID, `{"progress":"bought"}`)

	gotWish(t, wish.ID, owner.ID)
	wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":true}`)
	if !isOnClaim(t, wish.ID, buyer.ID) || len(givenGiftsOf(t, buyer.ID).Given) != 0 {
		t.Error("undoing didn't restore the claim")
	}

	gotWish(t, wish.ID, owner.ID)
	wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":false}`)
	if isOnClaim(t, wish.ID, buyer.ID) || len(givenGiftsOf(t, buyer.ID).Given) != 1 {
		t.Error("wanting another took the gift from the buyer's history or left it claimed")
	}
}

func TestPutBackWishRefusals(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	foreign := createTestWishlist(t, stranger.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	put := func(userID uuid.UUID, body string) (int, string) {
		w := wishAction(t, PutBackWish, "POST", wish.ID, userID, "", body)
		message, _ := parseWishBody(t, w)["error"].(string)
		return w.Code, message
	}
	if code, message := put(owner.ID, `{}`); code != 400 || message != "Failed to find wish." {
		t.Errorf("putting back a wish on its list = %d %q", code, message)
	}
	gotWish(t, wish.ID, owner.ID)
	if code, message := put(stranger.ID, `{}`); code != 400 || message != "Failed to find wish." {
		t.Errorf("a stranger = %d %q, want 400 as if there were no wish", code, message)
	}

	namesake := wishTestCreateNamedWish(t, owner.ID, wishlist.ID, wish.Name, time.Now())
	if code, message := put(owner.ID, `{}`); code != 400 || message != "There is already a wish with that name in that wishlist." {
		t.Errorf("a taken name = %d %q", code, message)
	}
	gotWish(t, namesake.ID, owner.ID)

	wishlist.Enabled = false
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatal(err)
	}
	if wishes, _ := receivedWishesOf(t, owner.ID); len(wishes) != 2 || !wishes[0].NeedsWishlist || !wishes[0].CanChange {
		t.Errorf("received = %+v, want both, needing a wishlist", wishes)
	}
	if code, _ := put(owner.ID, `{}`); code != 400 {
		t.Errorf("no wishlist = %d, want 400", code)
	}
	if code, _ := put(owner.ID, fmt.Sprintf(`{"wishlist_id":%q}`, foreign.ID)); code != 400 {
		t.Errorf("someone else's wishlist = %d, want 400", code)
	}
	fresh := createTestWishlist(t, owner.ID)
	if code, message := put(owner.ID, fmt.Sprintf(`{"wishlist_id":%q}`, fresh.ID)); code != 200 {
		t.Errorf("a new wishlist = %d %q, want 200", code, message)
	}
	if lists, err := database.GetWishlistsByWishID(wish.ID); err != nil || len(lists) != 1 || lists[0].ID != fresh.ID {
		t.Errorf("lists = (%v, %v), want the new one", lists, err)
	}
}

// Like deleting, both change the wish on every list it is on.
func TestEndingClaimsTakesEveryList(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	first, second := createTestWishlist(t, owner.ID), createTestWishlist(t, owner.ID)
	addWishCollaborator(t, first.ID, collaborator.ID)
	shared := createTestWish(t, owner.ID, first.ID)
	placeWish(t, owner.ID, shared.ID, second.ID)
	single := createTestWish(t, owner.ID, first.ID)

	for _, handler := range []gin.HandlerFunc{GotWish, StillWantWish} {
		if w := wishAction(t, handler, "POST", shared.ID, collaborator.ID, "", ""); w.Code != 400 {
			t.Errorf("a collaborator on one of two lists = %d, want 400", w.Code)
		}
	}
	if w := afterOccasion(t, first.ID, collaborator.ID, fmt.Sprintf(`{"got":[%q,%q]}`, single.ID, shared.ID)); w.Code != 400 {
		t.Errorf("a checklist with that wish = %d, want 400", w.Code)
	}
	if !wishTestWishEnabled(t, single.ID) {
		t.Error("a refused checklist changed one of its wishes")
	}
	gotWish(t, shared.ID, owner.ID)
	wishes, _ := receivedWishesOf(t, collaborator.ID)
	if len(wishes) != 1 || wishes[0].CanChange || len(wishes[0].Wishlists) != 1 || wishes[0].Wishlists[0].ID != first.ID {
		t.Errorf("received for the collaborator = %+v, want it unchangeable, naming only their list", wishes)
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"put back": wishAction(t, PutBackWish, "POST", shared.ID, collaborator.ID, "", `{}`),
		"delete":   wishAction(t, DeleteReceivedWish, "DELETE", shared.ID, collaborator.ID, "", ""),
	} {
		if w.Code != 400 {
			t.Errorf("%s by the collaborator = %d, want 400", name, w.Code)
		}
	}
}

func TestAfterOccasionRefusals(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist, other := createTestWishlist(t, owner.ID), createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	elsewhere := createTestWish(t, owner.ID, other.ID)
	cases := map[string]struct {
		userID uuid.UUID
		body   string
	}{
		"nothing chosen":    {owner.ID, `{}`},
		"nil ID":            {owner.ID, `{"got":["00000000-0000-0000-0000-000000000000"]}`},
		"listed twice":      {owner.ID, fmt.Sprintf(`{"got":[%q],"still_want":[%q]}`, wish.ID, wish.ID)},
		"on another list":   {owner.ID, fmt.Sprintf(`{"got":[%q,%q]}`, wish.ID, elsewhere.ID)},
		"unknown wish":      {owner.ID, fmt.Sprintf(`{"got":[%q,%q]}`, wish.ID, uuid.New())},
		"not their list":    {stranger.ID, fmt.Sprintf(`{"got":[%q]}`, wish.ID)},
		"malformed request": {owner.ID, `{"got":"x"}`},
	}
	for name, c := range cases {
		if w := afterOccasion(t, wishlist.ID, c.userID, c.body); w.Code != 400 {
			t.Errorf("%s = %d %s, want 400", name, w.Code, w.Body.String())
		}
	}
	if !wishTestWishEnabled(t, wish.ID) {
		t.Error("a refused checklist changed a wish")
	}
}

// The image of a received wish is for whoever has it on their page, even when
// its list was public, and goes once it is deleted for good.
func TestImageOfReceivedWish(t *testing.T) {
	setupControllersDB(t)
	dir := wishTestImageDir(t)
	owner, member, wishlist, wish := claimSetup(t)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := imageFilePath(dir, wish.ID, false)
	if err := os.WriteFile(path, imageTestRandomImageBytes(t, 20, 20, false), 0644); err != nil {
		t.Fatal(err)
	}
	public := true
	wishlist.Public = &public
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatal(err)
	}
	gotWish(t, wish.ID, owner.ID)
	wishlist.Enabled = false
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatal(err)
	}
	deleteWishlistImages(wishlist.ID)

	if w := wishAction(t, APIGetWishImage, "GET", wish.ID, owner.ID, "", ""); w.Code != 200 {
		t.Errorf("the owner = %d %s, want 200", w.Code, w.Body.String())
	}
	if w := wishAction(t, APIGetWishImage, "GET", wish.ID, member.ID, "", ""); w.Code == 200 {
		t.Error("someone the list was shared with loads the image of a received wish")
	}
	if code, _ := getWithParams(APIGetWishImage, "/", gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, nil); code == 200 {
		t.Error("the image of a received wish is public")
	}
	if w := wishAction(t, DeleteReceivedWish, "DELETE", wish.ID, owner.ID, "", ""); w.Code != 200 {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("image after deleting the wish: %v, want it gone", err)
	}
}

func TestReceivedHandlersNeedASession(t *testing.T) {
	wish := gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	runUnauthenticatedCases(t, []dbErrorCase{
		{name: "got it", handler: GotWish, method: "POST", path: "/", params: wish},
		{name: "still want", handler: StillWantWish, method: "POST", path: "/", params: wish},
		{name: "after occasion", handler: AfterOccasion, method: "POST", path: "/", body: `{}`},
		{name: "received", handler: GetReceivedWishes, method: "GET", path: "/"},
		{name: "put back", handler: PutBackWish, method: "POST", path: "/", body: `{}`, params: wish},
		{name: "delete", handler: DeleteReceivedWish, method: "DELETE", path: "/", params: wish},
		{name: "given", handler: GetGivenGifts, method: "GET", path: "/"},
		{name: "confirm", handler: ConfirmGivenGift, method: "POST", path: "/"},
		{name: "remove", handler: RemoveGivenGift, method: "DELETE", path: "/"},
	})
}

func TestReceivedHandlersInjectedFailures(t *testing.T) {
	fixture := func(handler gin.HandlerFunc, method, body string, received bool) func(t *testing.T) wishTestReq {
		return func(t *testing.T) wishTestReq {
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			wish := createTestWish(t, owner.ID, wishlist.ID)
			if received {
				gotWish(t, wish.ID, owner.ID)
			}
			return wishTestReq{handler: handler, method: method, body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: owner.ID}
		}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "got it: lists", fixture: fixture(GotWish, "POST", "", false), op: "query", table: "wishlists", want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "got it: save", fixture: fixture(GotWish, "POST", "", false), op: "update", table: "wishes", want: 500, wantErr: "Failed to update wish."},
		{name: "received: list", fixture: fixture(GetReceivedWishes, "GET", "", true), op: "query", table: "wishes", want: 500, wantErr: "Failed to get your received gifts."},
		{name: "received: owner", fixture: fixture(GetReceivedWishes, "GET", "", true), op: "query", table: "users", want: 500, wantErr: "Failed to get your received gifts."},
		{name: "put back: wish", fixture: fixture(PutBackWish, "POST", "{}", true), op: "query", table: "wishes", want: 500, wantErr: "Failed to get wish."},
		{name: "put back: save", fixture: fixture(PutBackWish, "POST", "{}", true), op: "update", table: "wishes", want: 500, wantErr: "Failed to put the wish back."},
		{name: "delete: save", fixture: fixture(DeleteReceivedWish, "DELETE", "", true), op: "update", table: "wishes", want: 500, wantErr: "Failed to delete wish."},
		{name: "given: claims", fixture: fixture(GetGivenGifts, "GET", "", true), op: "query", table: "wish_claims", want: 500, wantErr: "Failed to get the gifts you've given."},
	})
}

// The buyer of a wish still wanted gets one e-mail, unless they can't see a
// list to claim it on any more.
func TestNotifyWishWantedAgain(t *testing.T) {
	setupControllersDB(t)
	restoreConfig(t)
	server := startMailSink(t)
	config.ConfigFile.SMTPEnabled = true
	config.ConfigFile.SMTPHost = "127.0.0.1"
	config.ConfigFile.SMTPPort = server.port
	config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword = "", ""
	config.ConfigFile.SMTPFrom = "wishes@example.com"

	_, buyer, _, wish := claimSetup(t)
	outsider := createTestUser(t)
	notifyWishWantedAgain(map[uuid.UUID][]uuid.UUID{wish.ID: {buyer.ID, outsider.ID}, uuid.New(): {buyer.ID}})
	if got := server.recipients(); len(got) != 1 || !strings.Contains(got[0], *buyer.Email) {
		t.Errorf("recipients = %v, want the buyer alone, once", got)
	}
}

// mailSink accepts e-mails and remembers who they were for.
type mailSink struct {
	port int
	mu   sync.Mutex
	to   []string
}

func (s *mailSink) recipients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.to...)
}

func startMailSink(t *testing.T) *mailSink {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	sink := &mailSink{port: listener.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go sink.serve(conn)
		}
	}()
	return sink
}

func (s *mailSink) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	reply := func(line string) { _, _ = fmt.Fprintf(conn, "%s\r\n", line) }
	reply("220 sink")
	inBody := false
	for lines := bufio.NewScanner(conn); lines.Scan(); {
		line := lines.Text()
		switch {
		case inBody:
			if line == "." {
				inBody = false
				reply("250 ok")
			}
		case strings.HasPrefix(line, "RCPT TO:"):
			s.mu.Lock()
			s.to = append(s.to, line)
			s.mu.Unlock()
			reply("250 ok")
		case line == "DATA":
			inBody = true
			reply("354 go on")
		case line == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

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

		// A wish on lists past their date, and one received in several parts.
		pastDate := time.Now().Add(-48 * time.Hour)
		wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Date, w.Expires = &pastDate, boolPtr(true) })
		fourth := createTestWish(t, owner.ID, wishlist.ID)
		if err := database.Instance.Model(&models.Wish{}).Where("wishes.id = ?", fourth.ID).Updates(map[string]interface{}{"name": "Fourth wish", "quantity": 3}).Error; err != nil {
			t.Fatal(err)
		}
		wish = fourth
		list()
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", `{"quantity":1}`))
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", ""))
		for range 2 {
			received()
			wishes, _ := receivedWishesOf(t, owner.ID)
			for _, part := range wishes {
				if part.RestReceived || part.AddsToWish {
					record(wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":true}`))
					break
				}
			}
			list()
		}
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", ""))
		record(wishAction(t, DeleteReceivedWish, "DELETE", wish.ID, owner.ID, "", ""))

		comingDate := time.Now().Add(48 * time.Hour)
		// Before the date, in part, put back again, and deleted.
		wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Date = &comingDate })
		third := createTestWish(t, owner.ID, wishlist.ID)
		if err := database.Instance.Model(&models.Wish{}).Where("wishes.id = ?", third.ID).Updates(map[string]interface{}{"name": "Third wish", "quantity": 3}).Error; err != nil {
			t.Fatal(err)
		}
		wish = third
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", `{"quantity":1}`))
		parts, _ := receivedWishesOf(t, owner.ID)
		received()
		record(wishAction(t, PutBackWish, "POST", parts[0].ID, owner.ID, "", `{"undo":true}`))
		list()
		claim()
		record(wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", ""))
		record(wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":true}`))
		list()
		deleted := wishAction(t, DeleteWish, "DELETE", wish.ID, owner.ID, "", "")
		if deleted.Code != 201 {
			t.Fatalf("delete = %d %s", deleted.Code, deleted.Body.String())
		}
		answers = append(answers, anonymous(deleted.Body.String(), owner, claimant))
		list()
		return answers
	}
	claimed, unclaimed := run(true), run(false)
	for i := range claimed {
		if claimed[i] != unclaimed[i] {
			t.Errorf("answer %d differs:\nclaimed:   %s\nunclaimed: %s", i, claimed[i], unclaimed[i])
		}
	}
}

// Which of a buyer's claims become given gifts, which are asked about, and
// who is e-mailed.
func TestGivenGiftsByProgress(t *testing.T) {
	past, future := time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour)
	const none, again, early = "nobody", "wanted again", "received early"
	cases := []struct {
		progress  string
		got       bool
		date      time.Time
		expires   bool
		wantGiven bool
		wantMail  string
	}{
		{"given", true, past, true, true, none},
		{"bought", true, past, true, true, none},
		{"planned", true, past, true, false, none},
		{"given", true, future, true, true, none},
		{"bought", true, future, true, false, early},
		{"planned", true, future, true, false, early},
		// Without an expiry date nothing says the occasion has been.
		{"bought", true, past, false, false, early},
		{"given", false, past, true, true, none},
		{"bought", false, past, true, false, again},
		{"planned", false, past, true, false, again},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s got=%v passed=%v expires=%v", c.progress, c.got, c.date == past, c.expires), func(t *testing.T) {
			setupControllersDB(t)
			told := captureEndedMail(t)
			owner, buyer, wishlist, wish := claimSetup(t)
			wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Date, w.Expires = &c.date, boolPtr(c.expires) })
			claimUnits(t, wish, wishlist, buyer.ID, 1)
			madeBeforeTheDate(t, wish.ID)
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
			if (c.got || c.wantGiven) != (gift.Wishlist == nil) || gift.CanRestore != (!c.got && !c.wantGiven) {
				t.Errorf("wishlist = %+v, can restore = %v", gift.Wishlist, gift.CanRestore)
			}
			got := none
			select {
			case mail := <-told:
				if len(mail.people) > 0 {
					got = mail.kind
				}
			case <-time.After(20 * time.Millisecond):
			}
			if got != c.wantMail {
				t.Errorf("e-mail = %s, want %s", got, c.wantMail)
			}
		})
	}
}

// madeBeforeTheDate dates the claims of a wish from before the date of its
// wishlists.
func madeBeforeTheDate(t *testing.T, wishID uuid.UUID) {
	t.Helper()
	if err := database.Instance.Model(&models.WishClaim{}).Where("wish_id = ?", wishID).UpdateColumn("created_at", time.Now().Add(-1000*24*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
}

// endedMail is an e-mail that would be sent about claims that ended or came
// back, and to whom.
type endedMail struct {
	kind   string
	people []uuid.UUID
}

func captureEndedMail(t *testing.T) chan endedMail {
	t.Helper()
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	told := make(chan endedMail, 8)
	again, early, restored, resumed, deleted := wishWantedAgainNotifier, wishReceivedEarlyNotifier, claimRestoredNotifier, claimResumedNotifier, deletedWishNotifier
	t.Cleanup(func() {
		wishWantedAgainNotifier, wishReceivedEarlyNotifier, claimRestoredNotifier, claimResumedNotifier, deletedWishNotifier = again, early, restored, resumed, deleted
	})
	claimResumedNotifier = func(_ uuid.UUID, people []uuid.UUID) { told <- endedMail{"resumed", people} }
	wishWantedAgainNotifier = func(buyers map[uuid.UUID][]uuid.UUID) {
		for _, people := range buyers {
			told <- endedMail{"wanted again", people}
		}
	}
	wishReceivedEarlyNotifier = func(wishes map[uuid.UUID]receivedWish, buyers map[uuid.UUID][]uuid.UUID) {
		for wishID := range wishes {
			told <- endedMail{"received early", buyers[wishID]}
		}
	}
	claimRestoredNotifier = func(_ uuid.UUID, people []uuid.UUID) { told <- endedMail{"restored", people} }
	deletedWishNotifier = func(_ models.Wish, _ []models.Wishlist, _ []models.Wishlist, lost lostClaims) {
		told <- endedMail{"deleted", append(append([]uuid.UUID{}, lost.released...), lost.asked...)}
	}
	return told
}

// What a buyer keeps when the wish, its list or their sight of it goes.
func TestGivenGiftsOutliveTheWish(t *testing.T) {
	ways := map[string]func(t *testing.T, owner, buyer models.User, wishlist models.Wishlist, wish models.Wish){
		"wish deleted": func(t *testing.T, owner, _ models.User, _ models.Wishlist, wish models.Wish) {
			if w := wishAction(t, DeleteWish, "DELETE", wish.ID, owner.ID, "", ""); w.Code != 201 {
				t.Fatalf("delete = %d %s", w.Code, w.Body.String())
			}
		},
		"taken off its only list": func(t *testing.T, owner, _ models.User, wishlist models.Wishlist, wish models.Wish) {
			w := wishTestSend(t, wishTestReq{handler: RemoveWishFromWishlist, method: "DELETE", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}, {Key: "wishlist_id", Value: wishlist.ID.String()}}}, authHeader(t, owner.ID, false))
			if w.Code != 200 {
				t.Fatalf("remove = %d %s", w.Code, w.Body.String())
			}
		},
		"list deleted": func(t *testing.T, owner, _ models.User, wishlist models.Wishlist, _ models.Wish) {
			w := wishTestSend(t, wishTestReq{handler: DeleteWishlist, method: "DELETE", params: gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}}}, authHeader(t, owner.ID, false))
			if w.Code != 200 && w.Code != 201 {
				t.Fatalf("delete list = %d %s", w.Code, w.Body.String())
			}
		},
		"group left": func(t *testing.T, _, buyer models.User, wishlist models.Wishlist, _ models.Wish) {
			if err := database.Instance.Model(&models.GroupMembership{}).Where("member_id = ?", buyer.ID).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
			releaseLostClaimsOnWishlists(wishlist.ID)
		},
	}
	for name, remove := range ways {
		for _, progress := range []string{"planned", "bought", "given"} {
			t.Run(name+" "+progress, func(t *testing.T) {
				setupControllersDB(t)
				told := captureEndedMail(t)
				owner, buyer, wishlist, wish := claimSetup(t)
				claimUnits(t, wish, wishlist, buyer.ID, 1)
				patchPlan(t, wish.ID, buyer.ID, fmt.Sprintf(`{"progress":%q}`, progress))
				remove(t, owner, buyer, wishlist, wish)

				gifts := givenGiftsOf(t, buyer.ID)
				if (len(gifts.Given) == 1) != (progress == "given") || (len(gifts.Unanswered) == 1) != (progress == "bought") {
					t.Errorf("gifts = %+v", gifts)
				}
				for _, gift := range gifts.Unanswered {
					if gift.Reason != models.WishClaimWishRemoved || gift.Wishlist != nil || gift.CanRestore {
						t.Errorf("gift = %+v, want one whose wish is gone", gift)
					}
				}
				if isOnClaim(t, wish.ID, buyer.ID) {
					t.Error("the claim is still live")
				}
				if name == "wish deleted" {
					if mail := <-told; (len(mail.people) == 1) != (progress != "given") {
						t.Errorf("e-mail = %+v, want one unless the gift was given", mail)
					}
				}
			})
		}
	}
}

func restoreClaim(t *testing.T, wishID, claimID, userID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return wishAction(t, RestoreWishClaim, "POST", wishID, userID, "", fmt.Sprintf(`{"claim_id":%q}`, claimID))
}

func TestStillGivingIt(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	patchPlan(t, wish.ID, buyer.ID, `{"progress":"bought","note":"Blue one"}`)
	stillWant := func() uuid.UUID {
		t.Helper()
		if w := wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", ""); w.Code != 200 {
			t.Fatalf("still want = %d %s", w.Code, w.Body.String())
		}
		return givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID
	}
	claimID := stillWant()
	if w := wishAction(t, RestoreWishClaim, "POST", wish.ID, buyer.ID, "", `{}`); w.Code != 400 {
		t.Errorf("restoring no claim = %d, want 400", w.Code)
	}
	if w := restoreClaim(t, wish.ID, claimID, owner.ID); w.Code != 400 {
		t.Errorf("the owner restoring = %d, want 400", w.Code)
	}
	if w := restoreClaim(t, wish.ID, claimID, buyer.ID); w.Code != 200 {
		t.Fatalf("restore = %d %s", w.Code, w.Body.String())
	}
	if gifts := givenGiftsOf(t, buyer.ID); !isOnClaim(t, wish.ID, buyer.ID) || len(gifts.Unanswered) != 0 {
		t.Errorf("gifts = %+v, want the claim live and nothing asked", gifts)
	}

	// Claiming anew from the list answers the question too.
	claimID = stillWant()
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Unanswered) != 0 {
		t.Errorf("gifts = %+v, want nothing asked about a wish claimed again", gifts)
	}
	if w := restoreClaim(t, wish.ID, claimID, buyer.ID); w.Code != 400 || !strings.Contains(w.Body.String(), "already claimed") {
		t.Errorf("restoring next to a live claim = %d %s, want 400", w.Code, w.Body.String())
	}
}

// Someone who has come to manage the wish isn't told whether others claimed
// it.
func TestManagerIsntToldWhetherAGiftCanBeRestored(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", "")
	addWishCollaborator(t, wishlist.ID, buyer.ID)
	if gift := givenGiftsOf(t, buyer.ID).Unanswered[0]; gift.CanRestore || gift.Wishlist != nil {
		t.Errorf("gift = %+v, want nothing about the wish now", gift)
	}
}

func TestGotSomeOfAWish(t *testing.T) {
	setup := func(t *testing.T) (owner, buyer models.User, wishlist models.Wishlist, wish models.Wish, part models.ReceivedWishObject) {
		setupControllersDB(t)
		owner, buyer, wishlist, wish = claimSetup(t)
		setWishQuantityForTest(t, wish.ID, 3)
		claimUnits(t, wish, wishlist, buyer.ID, 2)
		for _, body := range []string{`{"quantity":0}`, `{"quantity":4}`, `{"quantity":-1}`} {
			if w := wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", body); w.Code != 400 {
				t.Errorf("got-it with %s = %d, want 400", body, w.Code)
			}
		}
		if w := wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", `{"quantity":1}`); w.Code != 200 {
			t.Fatalf("got-it = %d %s", w.Code, w.Body.String())
		}
		wishes, _ := receivedWishesOf(t, owner.ID)
		if len(wishes) != 1 || wishes[0].Quantity != 1 || !wishes[0].AddsToWish {
			t.Fatalf("received = %+v, want 1 that adds to the wish", wishes)
		}
		return owner, buyer, wishlist, wish, wishes[0]
	}
	quantityOf := func(t *testing.T, wishID uuid.UUID) int {
		t.Helper()
		wish, err := database.GetWishByWishID(wishID)
		if err != nil {
			t.Fatal(err)
		} else if wish == nil {
			return 0
		}
		return wish.Quantity
	}

	t.Run("the rest still wanted", func(t *testing.T) {
		owner, buyer, _, wish, part := setup(t)
		if gift := givenGiftsOf(t, buyer.ID).Unanswered; len(gift) != 1 || !gift[0].CanRestore || quantityOf(t, wish.ID) != 2 {
			t.Errorf("asked = %+v, want the buyer able to go on", gift)
		}
		if w := wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":true}`); w.Code != 200 {
			t.Fatalf("put back = %d %s", w.Code, w.Body.String())
		}
		if wishes, _ := receivedWishesOf(t, owner.ID); len(wishes) != 0 || quantityOf(t, wish.ID) != 3 {
			t.Errorf("received = %+v, want none and 3 wanted", wishes)
		}
	})
	t.Run("the rest received", func(t *testing.T) {
		owner, _, _, wish, part := setup(t)
		gotWish(t, wish.ID, owner.ID)
		if w := wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":false}`); w.Code != 200 {
			t.Fatalf("put back = %d %s", w.Code, w.Body.String())
		}
		if quantityOf(t, wish.ID) != 1 || quantityOf(t, part.ID) != 0 {
			t.Error("the wish isn't back for as many as the part")
		}
		rest, _ := receivedWishesOf(t, owner.ID)
		if len(rest) != 1 || rest[0].Quantity != 2 || !rest[0].AddsToWish {
			t.Fatalf("received = %+v, want the other 2, that add to the wish", rest)
		}
		if w := wishAction(t, PutBackWish, "POST", rest[0].ID, owner.ID, "", `{"undo":false}`); w.Code != 200 || quantityOf(t, wish.ID) != 3 {
			t.Errorf("put back = %d %s, want all 3 wanted", w.Code, w.Body.String())
		}
	})
	t.Run("the rest received, its name taken since", func(t *testing.T) {
		owner, _, wishlist, wish, part := setup(t)
		gotWish(t, wish.ID, owner.ID)
		clash := createTestWish(t, owner.ID, wishlist.ID)
		if err := database.Instance.Model(&models.Wish{}).Where("id = ?", clash.ID).Update("name", wish.Name).Error; err != nil {
			t.Fatal(err)
		}
		if w := wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":false}`); w.Code != 400 || !strings.Contains(w.Body.String(), "Rename that one first") || !strings.Contains(w.Body.String(), "Wishlist ") {
			t.Errorf("put back = %d %s, want the clash explained", w.Code, w.Body.String())
		}
	})
	t.Run("the rest deleted", func(t *testing.T) {
		owner, _, _, wish, part := setup(t)
		wishAction(t, DeleteWish, "DELETE", wish.ID, owner.ID, "", "")
		if w := wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":true}`); w.Code != 200 || quantityOf(t, part.ID) != 1 {
			t.Errorf("put back = %d %s, want a wish of its own", w.Code, w.Body.String())
		}
	})
	t.Run("the rest on a list the caller can't change", func(t *testing.T) {
		owner, _, _, wish, part := setup(t)
		foreign := createTestWishlist(t, createTestUser(t).ID)
		if err := database.AddWishToWishlist(wish.ID, foreign.ID, nil); err != nil {
			t.Fatal(err)
		}
		if w := wishAction(t, PutBackWish, "POST", part.ID, owner.ID, "", `{"undo":true}`); w.Code != 400 || quantityOf(t, wish.ID) != 2 {
			t.Errorf("put back = %d %s, want it refused", w.Code, w.Body.String())
		}
	})
	t.Run("in the checklist", func(t *testing.T) {
		setupControllersDB(t)
		owner, _, wishlist, wish := claimSetup(t)
		setWishQuantityForTest(t, wish.ID, 3)
		for _, body := range []string{`{"got":[],"still_want":[%[1]q],"got_quantities":{%[1]q:1}}`, `{"got":[%[1]q],"got_quantities":{%[1]q:0}}`, `{"got":[%[1]q],"got_quantities":{%[1]q:4}}`} {
			if w := afterOccasion(t, wishlist.ID, owner.ID, fmt.Sprintf(body, wish.ID)); w.Code != 400 {
				t.Errorf("%s = %d, want 400", body, w.Code)
			}
		}
		if w := afterOccasion(t, wishlist.ID, owner.ID, fmt.Sprintf(`{"got":[%[1]q],"got_quantities":{%[1]q:2}}`, wish.ID)); w.Code != 200 || quantityOf(t, wish.ID) != 1 {
			t.Errorf("answer = %d %s, want 1 left", w.Code, w.Body.String())
		}
	})
}

// A received wish finds its category again, and a mistaken answer changes
// nothing for the buyer who had dismissed the question.
func TestUndoBringsEverythingBack(t *testing.T) {
	setupControllersDB(t)
	told := captureEndedMail(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	category := models.WishCategory{Name: "Garden", WishlistID: wishlist.ID, OwnerID: owner.ID, Enabled: true}
	category.ID = uuid.New()
	if err := database.CreateWishCategoryInDB(category); err != nil {
		t.Fatal(err)
	}
	if err := database.Instance.Model(&models.WishlistWish{}).Where("wish_id = ?", wish.ID).Update("category_id", category.ID).Error; err != nil {
		t.Fatal(err)
	}
	claimUnits(t, wish, wishlist, buyer.ID, 1)
	madeBeforeTheDate(t, wish.ID)
	setDate(t, wishlist, -1)
	gotWish(t, wish.ID, owner.ID)
	nextMail(told)
	claimID := givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID
	wishTestSend(t, wishTestReq{handler: RemoveGivenGift, method: "DELETE", params: gin.Params{{Key: "claim_id", Value: claimID.String()}}}, authHeader(t, buyer.ID, false))
	CleanupWishCategoryIfEmpty(category.ID)

	if w := wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":true}`); w.Code != 200 {
		t.Fatalf("put back = %d %s", w.Code, w.Body.String())
	}
	if !isOnClaim(t, wish.ID, buyer.ID) {
		t.Error("the buyer's claim isn't back")
	}
	if placements, err := database.GetWishPlacements(wish.ID); err != nil || placements[0].CategoryID == nil || *placements[0].CategoryID != category.ID {
		t.Errorf("placements = (%+v, %v), want its category kept", placements, err)
	}
	if mail := <-told; mail.kind != "restored" || len(mail.people) != 1 || mail.people[0] != buyer.ID {
		t.Errorf("e-mail = %+v, want the buyer told their claim is back", mail)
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
	madeBeforeTheDate(t, wish.ID)
	setDate(t, wishlist, -1)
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
	madeBeforeTheDate(t, wish.ID)
	setDate(t, wishlist, -1)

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
	if code, message := put(owner.ID, `{}`); code != 400 || !strings.Contains(message, wishlist.Name+"” already has a wish with that name") {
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

	wishlists, err := database.GetWishlistsByWishID(wish.ID)
	if err != nil {
		t.Fatal(err)
	}
	notifyWishReceivedEarly(map[uuid.UUID]receivedWish{wish.ID: {name: wish.Name, wishlists: wishlists}}, map[uuid.UUID][]uuid.UUID{wish.ID: {buyer.ID, outsider.ID}})
	notifyClaimRestored(wish.ID, []uuid.UUID{buyer.ID, outsider.ID})
	if got := server.recipients(); len(got) != 3 {
		t.Errorf("recipients = %v, want the buyer told of each", got)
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

func setDate(t *testing.T, wishlist models.Wishlist, days int) {
	t.Helper()
	date := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Date, w.Expires = &date, boolPtr(true) })
}

func setProgress(t *testing.T, wishID, userID uuid.UUID, progress string) {
	t.Helper()
	if w := patchPlan(t, wishID, userID, fmt.Sprintf(`{"progress":%q}`, progress)); w.Code != 200 {
		t.Fatalf("plan = %d %s", w.Code, w.Body.String())
	}
}

func mustDo(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code < 200 || w.Code > 299 {
		t.Fatalf("answer = %d %s", w.Code, w.Body.String())
	}
}

// nextMail returns the next e-mail that has anyone to go to, or none.
func nextMail(told chan endedMail) endedMail {
	for {
		select {
		case mail := <-told:
			if len(mail.people) > 0 {
				return mail
			}
		case <-time.After(50 * time.Millisecond):
			return endedMail{kind: "nobody"}
		}
	}
}

// A bought gift only counts as given when the wish was received on the
// occasion it was bought for.
func TestGotItGoesByTheOccasionOfTheClaim(t *testing.T) {
	claimed := func(wishID uuid.UUID, at time.Time) func(t *testing.T) {
		return func(t *testing.T) {
			if err := database.Instance.Model(&models.WishClaim{}).Where("wish_id = ?", wishID).UpdateColumn("created_at", at).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	longAgo := time.Now().Add(-100 * 24 * time.Hour)
	cases := []struct {
		name      string
		setup     func(t *testing.T, owner, buyer models.User, wishlist models.Wishlist, wish models.Wish)
		wantGiven bool
	}{
		{"before the date of a passed list", func(t *testing.T, _, _ models.User, wishlist models.Wishlist, wish models.Wish) {
			setDate(t, wishlist, -10)
			claimed(wish.ID, longAgo)(t)
		}, true},
		{"after the date", func(t *testing.T, _, _ models.User, wishlist models.Wishlist, _ models.Wish) {
			setDate(t, wishlist, -10)
		}, false},
		{"for a list to come, with a passed one they can't see", func(t *testing.T, owner, _ models.User, wishlist models.Wishlist, wish models.Wish) {
			setDate(t, wishlist, 10)
			old := createTestWishlist(t, owner.ID)
			setDate(t, old, -10)
			mustDo(t, placeWish(t, owner.ID, wish.ID, old.ID))
			claimed(wish.ID, longAgo)(t)
		}, false},
		{"with a list to come they can see", func(t *testing.T, owner, buyer models.User, wishlist models.Wishlist, wish models.Wish) {
			setDate(t, wishlist, -10)
			next := makeClaimable(t, createTestWishlist(t, owner.ID))
			setDate(t, next, 10)
			group := createTestGroup(t, owner.ID)
			addGroupMembership(t, group.ID, buyer.ID)
			addWishlistMembership(t, next.ID, group.ID)
			mustDo(t, placeWish(t, owner.ID, wish.ID, next.ID))
			claimed(wish.ID, longAgo)(t)
		}, false},
		{"with a list to come they can't see", func(t *testing.T, owner, _ models.User, wishlist models.Wishlist, wish models.Wish) {
			setDate(t, wishlist, -10)
			hidden := createTestWishlist(t, owner.ID)
			setDate(t, hidden, 10)
			mustDo(t, placeWish(t, owner.ID, wish.ID, hidden.ID))
			claimed(wish.ID, longAgo)(t)
		}, true},
		{"before the date, but resumed after it", func(t *testing.T, owner, buyer models.User, wishlist models.Wishlist, wish models.Wish) {
			setDate(t, wishlist, -10)
			claimed(wish.ID, longAgo)(t)
			mustDo(t, wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", ""))
			mustDo(t, restoreClaim(t, wish.ID, givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID, buyer.ID))
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			told := captureEndedMail(t)
			owner, buyer, wishlist, wish := claimSetup(t)
			mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
			setProgress(t, wish.ID, buyer.ID, "bought")
			c.setup(t, owner, buyer, wishlist, wish)
			for nextMail(told).kind != "nobody" {
			}
			gotWish(t, wish.ID, owner.ID)
			gifts := givenGiftsOf(t, buyer.ID)
			if (len(gifts.Given) == 1) != c.wantGiven || len(gifts.Given)+len(gifts.Unanswered) != 1 {
				t.Errorf("gifts = %+v, want it given: %v", gifts, c.wantGiven)
			}
			if mail := nextMail(told); (mail.kind == "nobody") != c.wantGiven {
				t.Errorf("e-mail = %+v, want one unless it was given", mail)
			}
		})
	}
}

// Claiming the wish again answers the older questions about it for good.
func TestOldQuestionsDontComeBack(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	for range 2 {
		mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
		mustDo(t, wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", ""))
	}
	if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Unanswered) != 1 {
		t.Errorf("asked = %+v, want the last claim alone", gifts.Unanswered)
	}
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	setProgress(t, wish.ID, buyer.ID, "given")
	gotWish(t, wish.ID, owner.ID)
	if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Given) != 1 || len(gifts.Unanswered) != 0 {
		t.Errorf("gifts = %+v, want one given and nothing asked", gifts)
	}
}

// A wish received in part keeps asking, without offering a second claim.
func TestReceivedInPartKeepsAsking(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	setWishQuantityForTest(t, wish.ID, 3)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	mustDo(t, wishAction(t, GotWish, "POST", wish.ID, owner.ID, "", `{"quantity":1}`))
	if gift := givenGiftsOf(t, buyer.ID).Unanswered[0]; gift.Reason != models.WishClaimWishReceivedInPart || !gift.CanRestore {
		t.Errorf("gift = %+v, want one received in part they can go on with", gift)
	}
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	if gifts := givenGiftsOf(t, buyer.ID).Unanswered; len(gifts) != 1 || gifts[0].CanRestore {
		t.Errorf("asked = %+v, want it still asked, without going on with it", gifts)
	}
}

// Wanting another tells the buyers, who can go on giving theirs.
func TestWantingAnotherReopensTheQuestion(t *testing.T) {
	setupControllersDB(t)
	told := captureEndedMail(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	setDate(t, wishlist, 10)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	setProgress(t, wish.ID, buyer.ID, "bought")
	gotWish(t, wish.ID, owner.ID)
	if mail := nextMail(told); mail.kind != "received early" {
		t.Errorf("e-mail = %+v, want the buyer told it was received", mail)
	}
	mustDo(t, wishAction(t, PutBackWish, "POST", wish.ID, owner.ID, "", `{"undo":false}`))
	if mail := nextMail(told); mail.kind != "wanted again" || mail.people[0] != buyer.ID {
		t.Errorf("e-mail = %+v, want the buyer told it can be claimed again", mail)
	}
	gift := givenGiftsOf(t, buyer.ID).Unanswered[0]
	if !gift.CanRestore || gift.Wishlist == nil {
		t.Fatalf("gift = %+v, want them able to go on", gift)
	}
	mustDo(t, restoreClaim(t, wish.ID, gift.Wish.WishClaim[0].ID, buyer.ID))
	if !isOnClaim(t, wish.ID, buyer.ID) {
		t.Error("the claim isn't live again")
	}
}

func TestUndoGiftAnswer(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	mustDo(t, wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", ""))
	claimID := givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID
	answer := func(handler gin.HandlerFunc, userID uuid.UUID, want int) {
		t.Helper()
		w := wishTestSend(t, wishTestReq{handler: handler, method: "POST", params: gin.Params{{Key: "claim_id", Value: claimID.String()}}}, authHeader(t, userID, false))
		if w.Code != want {
			t.Errorf("answer = %d %s, want %d", w.Code, w.Body.String(), want)
		}
	}
	answer(UndoGiftAnswer, buyer.ID, 400)
	for _, handler := range []gin.HandlerFunc{ConfirmGivenGift, RemoveGivenGift} {
		answer(handler, buyer.ID, 200)
		answer(UndoGiftAnswer, owner.ID, 400)
		answer(UndoGiftAnswer, buyer.ID, 200)
		if gifts := givenGiftsOf(t, buyer.ID); len(gifts.Unanswered) != 1 || !gifts.Unanswered[0].CanRestore {
			t.Errorf("gifts = %+v, want the question back", gifts)
		}
	}
	answer(RemoveGivenGift, buyer.ID, 200)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	answer(UndoGiftAnswer, buyer.ID, 400)
}

// Whoever buys a gift with someone still giving it is back on the claim, and
// told.
func TestStillGivingItTogether(t *testing.T) {
	setupControllersDB(t)
	told := captureEndedMail(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	partner := secondClaimant(t, wishlist)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	joinClaimForTest(t, wish.ID, partner.ID)
	mustDo(t, wishAction(t, StillWantWish, "POST", wish.ID, owner.ID, "", ""))
	nextMail(told)
	mustDo(t, restoreClaim(t, wish.ID, givenGiftsOf(t, buyer.ID).Unanswered[0].Wish.WishClaim[0].ID, buyer.ID))
	if mail := nextMail(told); mail.kind != "resumed" || len(mail.people) != 1 || mail.people[0] != partner.ID {
		t.Errorf("e-mail = %+v, want the partner alone told", mail)
	}
	if !isOnClaim(t, wish.ID, partner.ID) {
		t.Error("the partner isn't back on the claim")
	}
}

// Someone back in the group can go on giving what they had bought.
func TestStillGivingItAfterLosingSight(t *testing.T) {
	setupControllersDB(t)
	_, buyer, wishlist, wish := claimSetup(t)
	mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
	setProgress(t, wish.ID, buyer.ID, "bought")
	member := func(enabled bool) {
		if err := database.Instance.Model(&models.GroupMembership{}).Where("member_id = ?", buyer.ID).Update("enabled", enabled).Error; err != nil {
			t.Fatal(err)
		}
	}
	member(false)
	releaseLostClaimsOnWishlists(wishlist.ID)
	gift := givenGiftsOf(t, buyer.ID).Unanswered[0]
	claimID := gift.Wish.WishClaim[0].ID
	if gift.CanRestore || gift.Wishlist != nil {
		t.Errorf("gift = %+v, want nothing about a wish out of sight", gift)
	}
	if w := restoreClaim(t, wish.ID, claimID, buyer.ID); w.Code != 400 {
		t.Errorf("going on out of sight = %d, want 400", w.Code)
	}
	member(true)
	if gift := givenGiftsOf(t, buyer.ID).Unanswered[0]; !gift.CanRestore || gift.Wishlist == nil {
		t.Errorf("gift = %+v, want them able to go on", gift)
	}
	mustDo(t, restoreClaim(t, wish.ID, claimID, buyer.ID))
}

// Those who had bought a wish that is gone are asked about it, not told that
// their claim was released.
func TestLostClaimsTellBoughtApart(t *testing.T) {
	for progress, want := range map[string][2]int{"planned": {1, 0}, "bought": {0, 1}, "given": {0, 0}} {
		setupControllersDB(t)
		_, buyer, wishlist, wish := claimSetup(t)
		mustDo(t, claimUnits(t, wish, wishlist, buyer.ID, 1))
		setProgress(t, wish.ID, buyer.ID, progress)
		if err := database.Instance.Model(&models.Wish{}).Where("id = ?", wish.ID).Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		lost, err := releaseClaimsOfThoseWhoLostSight(wish.ID)
		if err != nil || len(lost.released) != want[0] || len(lost.asked) != want[1] {
			t.Errorf("%s: lost = (%+v, %v), want %v", progress, lost, err, want)
		}
	}
}

// The occasion goes by every list of the wish, and only someone who can
// change them all is told.
func TestWishOccasion(t *testing.T) {
	setupControllersDB(t)
	owner, buyer, wishlist, wish := claimSetup(t)
	shown := func(userID uuid.UUID) string {
		t.Helper()
		return shownWish(t, wishlist.ID, userID, wish.ID)["occasion"].(string)
	}
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Expires = boolPtr(false) })
	if got := shown(owner.ID); got != models.WishOccasionNone {
		t.Errorf("without a date = %q", got)
	}
	setDate(t, wishlist, -10)
	if got := shown(owner.ID); got != models.WishOccasionPast {
		t.Errorf("past its date = %q", got)
	}
	next := createTestWishlist(t, owner.ID)
	setDate(t, next, 10)
	mustDo(t, placeWish(t, owner.ID, wish.ID, next.ID))
	if got := shown(owner.ID); got != models.WishOccasionComing {
		t.Errorf("with a list to come = %q", got)
	}
	if got := shown(buyer.ID); got != "" {
		t.Errorf("a buyer sees the occasion %q", got)
	}
	foreign := createTestWishlist(t, createTestUser(t).ID)
	if err := database.AddWishToWishlist(wish.ID, foreign.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := shown(owner.ID); got != "" {
		t.Errorf("someone who can't change every list sees the occasion %q", got)
	}
}

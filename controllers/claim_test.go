package controllers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// getMyClaims runs GET /claims as userID and returns the claims listed.
func getMyClaims(t *testing.T, userID uuid.UUID) []models.ClaimOverviewObject {
	t.Helper()
	w := wishTestSend(t, wishTestReq{handler: GetMyClaims, method: "GET", path: "/api/auth/claims"}, authHeader(t, userID, false))
	if w.Code != 200 {
		t.Fatalf("GetMyClaims status = %d; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Claims []models.ClaimOverviewObject `json:"claims"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse the answer: %v", err)
	}
	return body.Claims
}

// patchPlan runs PATCH /wishes/:id/claim/plan as userID.
func patchPlan(t *testing.T, wishID, userID uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{
		handler: UpdateWishClaimPlan,
		method:  "PATCH",
		path:    "/api/auth/wishes/" + wishID.String() + "/claim/plan",
		body:    body,
		params:  gin.Params{{Key: "wish_id", Value: wishID.String()}},
	}, authHeader(t, userID, false))
}

// ownClaim returns the claim in an overview that carries the plan.
func ownClaim(t *testing.T, overview models.ClaimOverviewObject) models.WishClaimObject {
	t.Helper()
	for _, claim := range overview.Wish.WishClaim {
		if claim.Plan != nil {
			return claim
		}
	}
	t.Fatalf("no claim with a plan in %+v", overview.Wish.WishClaim)
	return models.WishClaimObject{}
}

func TestGetMyClaimsListsOnlyTheCallersClaims(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	other := createTestWish(t, owner.ID, wishlist.ID)
	stranger := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, stranger.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	wishTestSeedClaim(t, other.ID, stranger.ID)

	claims := getMyClaims(t, claimant.ID)
	if len(claims) != 1 || claims[0].Wish.ID != wish.ID || claims[0].Wishlist.ID != wishlist.ID {
		t.Fatalf("claims = %+v, want only the claimant's wish on its list", claims)
	}
	claim := ownClaim(t, claims[0])
	if claim.Plan.Progress != models.WishClaimPlanned || len(claim.Plan.Contributions) != 1 || claim.Plan.Contributions[0].User.ID != claimant.ID {
		t.Errorf("plan = %+v, want planned with the claimant's empty amount", claim.Plan)
	}
	if claims[0].Wish.Owner.ID != owner.ID {
		t.Errorf("recipient = %v, want the wish's owner", claims[0].Wish.Owner.ID)
	}

	// The wish's owner learns nothing.
	if claims := getMyClaims(t, owner.ID); len(claims) != 0 {
		t.Errorf("owner's claims = %+v, want none", claims)
	}
}

// Someone on a claim who has since come to collaborate on one of the wish's
// lists sees no claims of it, so it isn't listed and its plan can't change.
func TestGetMyClaimsLeavesOutWishesTheCallerManages(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	addWishCollaborator(t, wishlist.ID, claimant.ID)

	if claims := getMyClaims(t, claimant.ID); len(claims) != 0 {
		t.Errorf("claims = %+v, want none", claims)
	}
	if w := patchPlan(t, wish.ID, claimant.ID, `{"progress":"bought"}`); w.Code != 400 {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

// A co-buyer who can't see the list the caller sees the wish through is
// shown as "Hidden User": their amount shows, their ID doesn't.
func TestGetMyClaimsMasksCoBuyersOnTheirOwn(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)
	if w := patchPlan(t, f.wish.ID, f.memberB.ID, `{"contribution":120}`); w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}

	claims := getMyClaims(t, f.memberA.ID)
	if len(claims) != 1 || claims[0].Wishlist.ID != f.listA.ID {
		t.Fatalf("claims = %+v, want the wish through list A", claims)
	}
	plan := ownClaim(t, claims[0]).Plan
	if len(plan.Contributions) != 2 {
		t.Fatalf("contributions = %+v, want two", plan.Contributions)
	}
	if own := plan.Contributions[0]; own.User.ID != f.memberA.ID || own.Amount != nil {
		t.Errorf("own entry = %+v, want member A with no amount", own)
	}
	hidden := plan.Contributions[1]
	if hidden.User.ID != uuid.Nil || hidden.User.FirstName != "Hidden" || hidden.Amount == nil || *hidden.Amount != 120 {
		t.Errorf("co-buyer entry = %+v, want a Hidden User paying 120", hidden)
	}
}

// With hidden claimers, people buying the gift together still see each
// other, in the plan as on the claim.
func TestGetMyClaimsShowsCoBuyersWithHiddenClaimers(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	wishlist.HideClaimers = boolPtr(true)
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatalf("failed to hide claimers: %v", err)
	}
	partner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, partner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	joinClaimForTest(t, wish.ID, partner.ID)

	plan := ownClaim(t, getMyClaims(t, claimant.ID)[0]).Plan
	if len(plan.Contributions) != 2 || plan.Contributions[1].User.ID != partner.ID {
		t.Errorf("contributions = %+v, want the partner named", plan.Contributions)
	}
}

// The plan is only in the answers about the caller's own claims: a wishlist
// lists no plan, not even on the caller's own claim.
func TestWishlistAnswersCarryNoPlan(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	if w := patchPlan(t, wish.ID, claimant.ID, `{"note":"Secret"}`); w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}

	w := wishTestSend(t, wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String()}, authHeader(t, claimant.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), `"plan"`) || strings.Contains(w.Body.String(), "Secret") {
		t.Errorf("wishlist answer carries the plan: %s", w.Body.String())
	}
}

func TestUpdateWishClaimPlan(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	w := patchPlan(t, wish.ID, claimant.ID, `{"progress":"bought","note":"  At the toy shop  ","contribution":49.5}`)
	if w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Claim models.ClaimOverviewObject `json:"claim"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse the answer: %v", err)
	}
	plan := ownClaim(t, body.Claim).Plan
	if plan.Progress != models.WishClaimBought || plan.Note != "At the toy shop" {
		t.Errorf("plan = %+v, want bought with the trimmed note", plan)
	}
	if amount := plan.Contributions[0].Amount; amount == nil || *amount != 49.5 {
		t.Errorf("amount = %v, want 49.5", amount)
	}

	if w := patchPlan(t, wish.ID, claimant.ID, `{"clear_contribution":true}`); w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	if amount := ownClaim(t, getMyClaims(t, claimant.ID)[0]).Plan.Contributions[0].Amount; amount != nil {
		t.Errorf("amount = %v, want it cleared", *amount)
	}
}

func TestUpdateWishClaimPlanRefusesBadRequests(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	cases := []struct {
		name, body, field string
	}{
		{"nothing to change", `{}`, ""},
		{"unknown progress", `{"progress":"wrapped"}`, "progress"},
		{"note too long", `{"note":"` + strings.Repeat("a", maxClaimNoteLength+1) + `"}`, "note"},
		{"note with markup", `{"note":"<b>"}`, ""},
		{"negative share", `{"contribution":-1}`, "contribution"},
		{"huge share", `{"contribution":1e12}`, "contribution"},
		{"set and clear", `{"contribution":1,"clear_contribution":true}`, "contribution"},
		{"no units", `{"quantity":0}`, "quantity"},
		{"too many units", `{"quantity":1000}`, "quantity"},
		{"more units than are left", `{"quantity":2}`, "quantity"},
		{"bad JSON", `{`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := patchPlan(t, wish.ID, claimant.ID, c.body)
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
			}
			if c.field != "" {
				if field, _ := parseWishBody(t, w)["field"].(string); field != c.field {
					t.Errorf("field = %q, want %q", field, c.field)
				}
			}
		})
	}

	// Nothing above changed the plan.
	if plan := ownClaim(t, getMyClaims(t, claimant.ID)[0]).Plan; plan.Progress != models.WishClaimPlanned || plan.Note != "" {
		t.Errorf("plan = %+v, want it untouched", plan)
	}
}

func TestUpdateWishClaimPlanRefusesThoseOffTheClaim(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, _, wish := claimSetup(t)

	// Nobody has claimed it, and its owner never may: both get one answer.
	for _, userID := range []uuid.UUID{claimant.ID, owner.ID} {
		if w := patchPlan(t, wish.ID, userID, `{"progress":"bought"}`); w.Code != 400 {
			t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
	}

	w, ctx := wishCtx("PATCH", "/", `{"progress":"bought"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-an-id"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	UpdateWishClaimPlan(ctx)
	if w.Code != 400 {
		t.Errorf("bad wish ID: status = %d, want 400", w.Code)
	}
}

func TestClaimEndpointsFailOnDatabaseErrors(t *testing.T) {
	cases := []struct {
		name    string
		op      string
		table   string
		skip    int
		handler gin.HandlerFunc
		method  string
		body    string
	}{
		{"listing the claims", "query", "wish_claims", 0, GetMyClaims, "GET", ""},
		{"reading a plan", "query", "wish_claim_participants", 1, GetMyClaims, "GET", ""},
		{"saving a plan", "update", "wish_claims", 0, UpdateWishClaimPlan, "PATCH", `{"progress":"given"}`},
		{"reading your claim", "query", "wish_claims", 0, GetMyClaim, "GET", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			_, claimant, _, wish := claimSetup(t)
			wishTestSeedClaim(t, wish.ID, claimant.ID)
			failDBOperation(t, c.op, c.table, c.skip)

			w := wishTestSend(t, wishTestReq{
				handler: c.handler,
				method:  c.method,
				path:    "/",
				body:    c.body,
				params:  gin.Params{{Key: "wish_id", Value: wish.ID.String()}},
			}, authHeader(t, claimant.ID, false))
			if w.Code != 500 {
				t.Errorf("status = %d, want 500; body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestSortClaimOverviews(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	at := func(days int) *time.Time {
		d := now.AddDate(0, 0, days)
		return &d
	}
	list := func(name string, date *time.Time, expires bool) models.ClaimOverviewObject {
		return models.ClaimOverviewObject{Wishlist: models.ClaimWishlistObject{ID: uuid.New(), Name: name, Date: date, Expires: expires}}
	}
	claims := []models.ClaimOverviewObject{
		list("long past", at(-60), true),
		list("forever", at(-90), false),
		list("next month", at(30), true),
		list("just past", at(-2), true),
		list("next week", at(7), true),
	}
	sortClaimOverviews(claims, now)

	want := []string{"next week", "next month", "forever", "just past", "long past"}
	for i, name := range want {
		if claims[i].Wishlist.Name != name {
			t.Fatalf("order = %v, want %v", claimNames(claims), want)
		}
	}
}

func claimNames(claims []models.ClaimOverviewObject) []string {
	names := make([]string, 0, len(claims))
	for _, claim := range claims {
		names = append(names, claim.Wishlist.Name)
	}
	return names
}

// A claim made on a list that has since stopped allowing claims is still
// listed, through that list, so its buyers can keep planning it.
func TestGetMyClaimsFallsBackToAListThatNoLongerAllowsClaims(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	wishlist.Claimable = boolPtr(false)
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatalf("failed to stop claims: %v", err)
	}

	claims := getMyClaims(t, claimant.ID)
	if len(claims) != 1 || claims[0].Wishlist.ID != wishlist.ID {
		t.Fatalf("claims = %+v, want the wish through its list", claims)
	}
	if w := patchPlan(t, wish.ID, claimant.ID, `{"progress":"given"}`); w.Code != 200 {
		t.Errorf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
}

// A claimer who can no longer see any of the wish's lists isn't shown it,
// and can't change its plan.
func TestGetMyClaimsLeavesOutWishesTheCallerCantSee(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	if err := database.Instance.Where("wishlist_id = ?", wishlist.ID).Delete(&models.WishlistMembership{}).Error; err != nil {
		t.Fatalf("failed to unshare the list: %v", err)
	}

	if claims := getMyClaims(t, claimant.ID); len(claims) != 0 {
		t.Errorf("claims = %+v, want none", claims)
	}
	if w := patchPlan(t, wish.ID, claimant.ID, `{"progress":"given"}`); w.Code != 400 {
		t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

func TestClaimEndpointsRefuseAMissingToken(t *testing.T) {
	setupControllersDB(t)
	cases := []struct {
		name    string
		handler gin.HandlerFunc
		body    string
	}{
		{"listing", GetMyClaims, ""},
		{"reading one", GetMyClaim, ""},
		{"planning", UpdateWishClaimPlan, `{"progress":"bought"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := wishTestSend(t, wishTestReq{handler: c.handler, method: "GET", path: "/", body: c.body, params: gin.Params{{Key: "wish_id", Value: uuid.NewString()}}}, "")
			if w.Code != 400 {
				t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestClaimEndpointsFailWhenTheWishlistsCantBeRead(t *testing.T) {
	cases := []struct {
		name    string
		handler gin.HandlerFunc
		body    string
	}{
		{"listing", GetMyClaims, ""},
		{"reading one", GetMyClaim, ""},
		{"planning", UpdateWishClaimPlan, `{"progress":"bought"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			_, claimant, _, wish := claimSetup(t)
			wishTestSeedClaim(t, wish.ID, claimant.ID)
			failDBOperation(t, "query", "wishlists", 0)

			w := wishTestSend(t, wishTestReq{handler: c.handler, method: "GET", path: "/", body: c.body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
			if w.Code != 500 {
				t.Errorf("status = %d, want 500; body=%s", w.Code, w.Body.String())
			}
		})
	}
}

// Lists on one date are ordered by name, and lists with one name by ID, so
// the page doesn't reorder itself between visits.
func TestSortClaimOverviewsBreaksTies(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	date := now.AddDate(0, 0, 3)
	low, high := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002")
	claims := []models.ClaimOverviewObject{
		{Wishlist: models.ClaimWishlistObject{ID: high, Name: "B", Date: &date, Expires: true}},
		{Wishlist: models.ClaimWishlistObject{ID: low, Name: "B", Date: &date, Expires: true}},
		{Wishlist: models.ClaimWishlistObject{ID: high, Name: "A", Date: &date, Expires: true}},
	}
	sortClaimOverviews(claims, now)
	if claims[0].Wishlist.Name != "A" || claims[1].Wishlist.ID != low || claims[2].Wishlist.ID != high {
		t.Errorf("order = %+v", claims)
	}
}

// showListToUser lets a user see a wishlist through a group of its owner's.
func showListToUser(t *testing.T, wishlist models.Wishlist, userID uuid.UUID) {
	t.Helper()
	group := createTestGroup(t, wishlist.OwnerID)
	addGroupMembership(t, group.ID, userID)
	addWishlistMembership(t, wishlist.ID, group.ID)
}

// A claim is listed under the wishlist it was made through, not the wish's
// first list, while its buyer can see that list; after that, under the
// first they can see.
func TestGetMyClaimsListsAClaimUnderTheListItWasMadeThrough(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	showListToUser(t, f.listB, f.memberA.ID)

	w := wishTestSend(t, wishTestReq{
		handler: RegisterWishClaim,
		method:  "POST",
		path:    "/",
		body:    `{"wishlist_id":"` + f.listB.ID.String() + `"}`,
		params:  gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}},
	}, authHeader(t, f.memberA.ID, false))
	if w.Code != 201 {
		t.Fatalf("claim status = %d; body=%s", w.Code, w.Body.String())
	}

	if claims := getMyClaims(t, f.memberA.ID); len(claims) != 1 || claims[0].Wishlist.ID != f.listB.ID {
		t.Fatalf("claims = %+v, want the wish under list B", claims)
	}

	if err := database.Instance.Where("wishlist_id = ? AND group_id IN (SELECT group_id FROM group_memberships WHERE member_id = ?)", f.listB.ID, f.memberA.ID).
		Delete(&models.WishlistMembership{}).Error; err != nil {
		t.Fatalf("failed to take list B from member A: %v", err)
	}
	if claims := getMyClaims(t, f.memberA.ID); len(claims) != 1 || claims[0].Wishlist.ID != f.listA.ID {
		t.Errorf("claims = %+v, want the wish under list A once B is out of sight", claims)
	}
}

// In the plan, a co-buyer is named when the viewer shares any of the wish's
// lists with them, even if not the one the plan is shown through; the
// wishlist page itself still masks them as before.
func TestGetMyClaimsNamesCoBuyersWhoShareAnyList(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	showListToUser(t, f.listB, f.memberA.ID)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)

	claims := getMyClaims(t, f.memberA.ID)
	if len(claims) != 1 || claims[0].Wishlist.ID != f.listA.ID {
		t.Fatalf("claims = %+v, want the wish under list A", claims)
	}
	plan := ownClaim(t, claims[0]).Plan
	if len(plan.Contributions) != 2 || plan.Contributions[1].User.ID != f.memberB.ID {
		t.Errorf("contributions = %+v, want member B named", plan.Contributions)
	}

	// Member B sees only list B, which member A can see too.
	claims = getMyClaims(t, f.memberB.ID)
	if len(claims) != 1 || claims[0].Wishlist.ID != f.listB.ID {
		t.Fatalf("member B's claims = %+v, want the wish under list B", claims)
	}
	if people := ownClaim(t, claims[0]).Plan.Contributions; people[0].User.ID != f.memberA.ID {
		t.Errorf("member B's view = %+v, want member A named", people)
	}

	// On list A's page, member B still can't be named: they can't see it.
	for _, raw := range wishesOnList(t, f.listA.ID, f.memberA.ID) {
		encoded, _ := json.Marshal(raw)
		if strings.Contains(string(encoded), f.memberB.ID.String()) {
			t.Errorf("list A's page names member B: %s", encoded)
		}
	}
}

func getMyClaim(t *testing.T, wishID, userID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{
		handler: GetMyClaim,
		method:  "GET",
		path:    "/api/auth/wishes/" + wishID.String() + "/claim",
		params:  gin.Params{{Key: "wish_id", Value: wishID.String()}},
	}, authHeader(t, userID, false))
}

func TestGetMyClaim(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, _, wish := claimSetup(t)

	// Nobody has claimed it, and its owner never may: both get one answer.
	for _, userID := range []uuid.UUID{claimant.ID, owner.ID} {
		if w := getMyClaim(t, wish.ID, userID); w.Code != 400 {
			t.Errorf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
	}

	wishTestSeedClaim(t, wish.ID, claimant.ID)
	w := getMyClaim(t, wish.ID, claimant.ID)
	if w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Claim models.ClaimOverviewObject `json:"claim"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse the answer: %v", err)
	}
	if body.Claim.Wish.ID != wish.ID || ownClaim(t, body.Claim).Plan.Progress != models.WishClaimPlanned {
		t.Errorf("claim = %+v, want the wish with a planned claim", body.Claim)
	}

	w, ctx := wishCtx("GET", "/", "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-an-id"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	GetMyClaim(ctx)
	if w.Code != 400 {
		t.Errorf("bad wish ID: status = %d, want 400", w.Code)
	}
}

// The organizer changes how many units the claim covers and whether others
// can chip in through the plan, as "Your claim" saves them; anyone else on
// it can't.
func TestUpdateWishClaimPlanChangesTheClaimsSettings(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	setWishQuantityForTest(t, f.wish.ID, 3)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)

	w := patchPlan(t, f.wish.ID, f.memberA.ID, `{"quantity":2,"open_to_join":true}`)
	if w.Code != 200 {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	claim := ownClaim(t, getMyClaims(t, f.memberA.ID)[0])
	if claim.Quantity != 2 || !claim.OpenToJoin {
		t.Errorf("claim = %d units, open %v; want 2 and open", claim.Quantity, claim.OpenToJoin)
	}

	w = patchPlan(t, f.wish.ID, f.memberB.ID, `{"open_to_join":false}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "organizes") {
		t.Errorf("joiner: status = %d, want 400 naming the organizer; body=%s", w.Code, w.Body.String())
	}
}

// Claiming can open the claim to others and start its plan, and chipping in
// can set what the caller pays.
func TestClaimAndJoinStartThePlan(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	showListToUser(t, f.listA, f.memberB.ID)
	send := func(handler gin.HandlerFunc, userID uuid.UUID, body string) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{
			handler: handler,
			method:  "POST",
			path:    "/",
			body:    body,
			params:  gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}},
		}, authHeader(t, userID, false))
	}

	w := send(RegisterWishClaim, f.memberA.ID, `{"wishlist_id":"`+f.listA.ID.String()+`","open_to_join":true,"note":" Red one ","contribution":300}`)
	if w.Code != 201 {
		t.Fatalf("claim: status = %d; body=%s", w.Code, w.Body.String())
	}
	claim := ownClaim(t, getMyClaims(t, f.memberA.ID)[0])
	if !claim.OpenToJoin || claim.Plan.Note != "Red one" {
		t.Errorf("claim = open %v, note %q; want open with the trimmed note", claim.OpenToJoin, claim.Plan.Note)
	}

	w = send(JoinWishClaim, f.memberB.ID, `{"wishlist_id":"`+f.listA.ID.String()+`","claim_id":"`+claim.ID.String()+`","contribution":200}`)
	if w.Code != 201 {
		t.Fatalf("join: status = %d; body=%s", w.Code, w.Body.String())
	}
	amounts := map[uuid.UUID]float64{}
	for _, person := range ownClaim(t, getMyClaims(t, f.memberB.ID)[0]).Plan.Contributions {
		if person.Amount != nil {
			amounts[person.User.ID] = *person.Amount
		}
	}
	if amounts[f.memberA.ID] != 300 || amounts[f.memberB.ID] != 200 {
		t.Errorf("amounts = %v, want 300 from member A and 200 from member B", amounts)
	}
}

// A claim or a join whose plan can't be held is refused before anything is
// saved.
func TestClaimAndJoinRefuseABadPlan(t *testing.T) {
	cases := []struct {
		name, body, field string
		join              bool
	}{
		{"claim with a negative share", `"contribution":-5}`, "contribution", false},
		{"claim with a long note", `"note":"` + strings.Repeat("a", maxClaimNoteLength+1) + `"}`, "note", false},
		{"join with a negative share", `"claim_id":"00000000-0000-0000-0000-00000000000a","contribution":-5}`, "contribution", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			_, claimant, wishlist, wish := claimSetup(t)
			handler := RegisterWishClaim
			if c.join {
				handler = JoinWishClaim
			}
			body := `{"wishlist_id":"` + wishlist.ID.String() + `",` + c.body
			w := wishTestSend(t, wishTestReq{handler: handler, method: "POST", path: "/", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
			}
			if field, _ := parseWishBody(t, w)["field"].(string); field != c.field {
				t.Errorf("field = %q, want %q", field, c.field)
			}
			if claims, _ := database.GetWishClaimFromWish(wish.ID); len(claims) != 0 {
				t.Errorf("claims = %+v, want none", claims)
			}
		})
	}
}

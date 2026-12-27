package controllers

import (
	"aunefyren/poenskelisten/config"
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
		// The last query of wishlist_memberships each makes is the one that
		// lists the members of the lists' groups.
		{"listing who can be added", "query", "wishlist_memberships", 3, GetClaimCoBuyerCandidates, "GET", ""},
		{"checking who is added", "query", "wishlist_memberships", 3, UpdateWishClaimPlan, "PATCH", `{"add_participants":["` + uuid.NewString() + `"]}`},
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
		{"listing who can be added", GetClaimCoBuyerCandidates, ""},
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
		{"listing who can be added", GetClaimCoBuyerCandidates, ""},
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

// planOf reads the plan of the caller's claim from an answer to PATCH
// /wishes/:id/claim/plan.
func planOf(t *testing.T, w *httptest.ResponseRecorder) models.WishClaimPlan {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Claim models.ClaimOverviewObject `json:"claim"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse the answer: %v", err)
	}
	return *ownClaim(t, body.Claim).Plan
}

// amountOf returns what a user pays in a plan, or nil.
func amountOf(t *testing.T, plan models.WishClaimPlan, userID uuid.UUID) *float64 {
	t.Helper()
	for _, contribution := range plan.Contributions {
		if contribution.User.ID == userID {
			return contribution.Amount
		}
	}
	t.Fatalf("%v isn't in the plan %+v", userID, plan.Contributions)
	return nil
}

// silenceAddedMail keeps the e-mail to someone added to a claim from being
// sent, and returns a channel that gets who it would have gone to.
func silenceAddedMail(t *testing.T) chan uuid.UUID {
	t.Helper()
	original := addedToClaimNotifier
	t.Cleanup(func() { addedToClaimNotifier = original })
	added := make(chan uuid.UUID, 10)
	addedToClaimNotifier = func(_ uuid.UUID, _ uuid.UUID, addedID uuid.UUID) { added <- addedID }
	return added
}

// silenceRemovedMail keeps the e-mail to someone taken off a claim from
// being sent, and returns a channel that gets who it would have gone to.
func silenceRemovedMail(t *testing.T) chan uuid.UUID {
	t.Helper()
	original := removedFromClaimNotifier
	t.Cleanup(func() { removedFromClaimNotifier = original })
	removed := make(chan uuid.UUID, 10)
	removedFromClaimNotifier = func(_ uuid.UUID, _ uuid.UUID, removedID uuid.UUID) { removed <- removedID }
	return removed
}

// getCandidates runs GET /wishes/:id/claim/candidates as userID.
func getCandidates(t *testing.T, wishID, userID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{
		handler: GetClaimCoBuyerCandidates,
		method:  "GET",
		path:    "/api/auth/wishes/" + wishID.String() + "/claim/candidates",
		params:  gin.Params{{Key: "wish_id", Value: wishID.String()}},
	}, authHeader(t, userID, false))
}

func candidateIDs(t *testing.T, w *httptest.ResponseRecorder) []uuid.UUID {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Users []models.UserMinimal `json:"users"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse the answer: %v", err)
	}
	ids := []uuid.UUID{}
	for _, user := range body.Users {
		ids = append(ids, user.ID)
	}
	return ids
}

func TestUpdateWishClaimPlanSetsThePrice(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	if plan := planOf(t, patchPlan(t, wish.ID, claimant.ID, `{"price":1299.5}`)); plan.Price == nil || *plan.Price != 1299.5 {
		t.Errorf("price = %v, want 1299.5", plan.Price)
	}
	if plan := planOf(t, patchPlan(t, wish.ID, claimant.ID, `{"clear_price":true}`)); plan.Price != nil {
		t.Errorf("price = %v, want it cleared", *plan.Price)
	}
}

// The organizer sets what each person on the claim pays; a co-buyer only
// what they pay themselves.
func TestUpdateWishClaimPlanSetsEveryonesShare(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	partner := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	joinClaimForTest(t, wish.ID, partner.ID)

	body := `{"contributions":[{"user_id":"` + claimant.ID.String() + `","amount":300},{"user_id":"` + partner.ID.String() + `","amount":200}]}`
	plan := planOf(t, patchPlan(t, wish.ID, claimant.ID, body))
	if got := amountOf(t, plan, claimant.ID); got == nil || *got != 300 {
		t.Errorf("organizer's share = %v, want 300", got)
	}
	if got := amountOf(t, plan, partner.ID); got == nil || *got != 200 {
		t.Errorf("partner's share = %v, want 200", got)
	}

	// The partner clears their own share through the list ...
	plan = planOf(t, patchPlan(t, wish.ID, partner.ID, `{"contributions":[{"user_id":"`+partner.ID.String()+`","amount":null}]}`))
	if got := amountOf(t, plan, partner.ID); got != nil {
		t.Errorf("partner's share = %v, want it cleared", *got)
	}
	// ... but can't set the organizer's.
	w := patchPlan(t, wish.ID, partner.ID, `{"contributions":[{"user_id":"`+claimant.ID.String()+`","amount":1}]}`)
	if w.Code != 400 || parseWishBody(t, w)["error"] != "Only the person who organizes this claim can change it." {
		t.Errorf("status = %d, want 400 for a co-buyer; body=%s", w.Code, w.Body.String())
	}
	// Nor can the organizer give someone off the claim a share.
	w = patchPlan(t, wish.ID, claimant.ID, `{"contributions":[{"user_id":"`+uuid.NewString()+`","amount":1}]}`)
	if w.Code != 400 || parseWishBody(t, w)["error"] != "That person isn't on this claim." {
		t.Errorf("status = %d, want 400 for a stranger; body=%s", w.Code, w.Body.String())
	}
}

func TestUpdateWishClaimPlanRefusesBadBudgets(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	self := claimant.ID.String()
	other := uuid.NewString()

	cases := []struct {
		name, body, field string
	}{
		{"zero price", `{"price":0}`, "price"},
		{"negative price", `{"price":-5}`, "price"},
		{"huge price", `{"price":1e12}`, "price"},
		{"set and clear the price", `{"price":5,"clear_price":true}`, "price"},
		{"a share without a person", `{"contributions":[{"user_id":"00000000-0000-0000-0000-000000000000","amount":1}]}`, "contributions"},
		{"two shares for one person", `{"contributions":[{"user_id":"` + other + `","amount":1},{"user_id":"` + other + `","amount":2}]}`, "contributions"},
		{"a negative share", `{"contributions":[{"user_id":"` + other + `","amount":-1}]}`, "contributions"},
		{"your share twice", `{"contribution":1,"contributions":[{"user_id":"` + self + `","amount":2}]}`, "contribution"},
		{"adding yourself", `{"add_participants":["` + self + `"]}`, "participants"},
		{"adding someone twice", `{"add_participants":["` + other + `","` + other + `"]}`, "participants"},
		{"adding no one", `{"add_participants":["00000000-0000-0000-0000-000000000000"]}`, "participants"},
		{"removing yourself", `{"remove_participants":["` + self + `"]}`, "participants"},
		{"adding and removing someone", `{"add_participants":["` + other + `"],"remove_participants":["` + other + `"]}`, "participants"},
		{"removing someone twice", `{"remove_participants":["` + other + `","` + other + `"]}`, "participants"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := patchPlan(t, wish.ID, claimant.ID, c.body)
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
			}
			if field, _ := parseWishBody(t, w)["field"].(string); field != c.field {
				t.Errorf("field = %q, want %q", field, c.field)
			}
		})
	}
}

// The organizer can add anyone who could claim the wish through a list they
// see too: not the wish's owner, its lists' collaborators, people only on
// lists the organizer doesn't see, or people on the claim already.
func TestGetClaimCoBuyerCandidates(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	friend, partner := createTestUser(t), createTestUser(t)
	groupA := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, groupA.ID, friend.ID)
	addGroupMembership(t, groupA.ID, partner.ID)
	addGroupMembership(t, groupA.ID, f.collaborator.ID)
	addGroupMembership(t, groupA.ID, f.owner.ID)
	addWishlistMembership(t, f.listA.ID, groupA.ID)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, partner.ID)

	got := candidateIDs(t, getCandidates(t, f.wish.ID, f.memberA.ID))
	if len(got) != 1 || got[0] != friend.ID {
		t.Errorf("candidates = %v, want only the friend %v", got, friend.ID)
	}

	// Only the organizer may ask, and only while they see their claim.
	if w := getCandidates(t, f.wish.ID, partner.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "Only the person who organizes this claim can change it." {
		t.Errorf("co-buyer: status = %d; body=%s", w.Code, w.Body.String())
	}
	if w := getCandidates(t, f.wish.ID, friend.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "You haven't claimed this wish." {
		t.Errorf("someone off the claim: status = %d; body=%s", w.Code, w.Body.String())
	}
	w, ctx := wishCtx("GET", "/", "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-an-id"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, f.memberA.ID, false))
	GetClaimCoBuyerCandidates(ctx)
	if w.Code != 400 {
		t.Errorf("bad wish ID: status = %d, want 400", w.Code)
	}
}

// The organizer adds a co-buyer with their share in one save, and they are
// told; taking them off again works the same way.
func TestUpdateWishClaimPlanAddsAndRemovesCoBuyers(t *testing.T) {
	setupControllersDB(t)
	added := silenceAddedMail(t)
	removed := silenceRemovedMail(t)
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	_, claimant, wishlist, wish := claimSetup(t)
	friend := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	body := `{"add_participants":["` + friend.ID.String() + `"],"contributions":[{"user_id":"` + friend.ID.String() + `","amount":75}]}`
	plan := planOf(t, patchPlan(t, wish.ID, claimant.ID, body))
	if got := amountOf(t, plan, friend.ID); got == nil || *got != 75 {
		t.Errorf("friend's share = %v, want 75", got)
	}
	// The e-mail goes in the background.
	select {
	case told := <-added:
		if told != friend.ID {
			t.Errorf("told %v, want the friend %v", told, friend.ID)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("nobody was told")
	}

	plan = planOf(t, patchPlan(t, wish.ID, claimant.ID, `{"remove_participants":["`+friend.ID.String()+`"]}`))
	if len(plan.Contributions) != 1 || isOnClaim(t, wish.ID, friend.ID) {
		t.Errorf("contributions = %+v, want only the organizer", plan.Contributions)
	}
	select {
	case told := <-removed:
		if told != friend.ID {
			t.Errorf("told %v of the removal, want the friend %v", told, friend.ID)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("nobody was told of the removal")
	}
	w := patchPlan(t, wish.ID, claimant.ID, `{"remove_participants":["`+friend.ID.String()+`"]}`)
	if w.Code != 400 || parseWishBody(t, w)["error"] != "That person isn't on this claim." {
		t.Errorf("removing them again: status = %d; body=%s", w.Code, w.Body.String())
	}
}

// Someone the organizer couldn't find among the candidates, and someone
// buying the wish on another claim, get one answer, so it doesn't say who is
// buying on a list that hides its claimers.
func TestUpdateWishClaimPlanRefusesToAddWhoCant(t *testing.T) {
	setupControllersDB(t)
	silenceAddedMail(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	wish.Quantity = 2
	if _, err := database.UpdateWishAndQuantityInDB(wish); err != nil {
		t.Fatalf("failed to raise the quantity: %v", err)
	}
	buyer := secondClaimant(t, wishlist)
	partner := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	wishTestSeedClaim(t, wish.ID, buyer.ID)
	stranger := createTestUser(t)

	var answers []string
	for _, personID := range []uuid.UUID{buyer.ID, stranger.ID, owner.ID} {
		w := patchPlan(t, wish.ID, claimant.ID, `{"add_participants":["`+personID.String()+`"]}`)
		if w.Code != 400 {
			t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
		answers = append(answers, w.Body.String())
	}
	if answers[0] != answers[1] || answers[1] != answers[2] {
		t.Errorf("answers differ: %q", answers)
	}

	// A co-buyer may not add anyone.
	claim, err := database.GetLiveClaimOfUser(wish.ID, claimant.ID)
	if err != nil || claim == nil {
		t.Fatalf("claim = (%v, %v), want the claimant's", claim, err)
	}
	participant := models.WishClaimParticipant{ClaimID: claim.ID, UserID: partner.ID}
	participant.ID = uuid.New()
	if err := database.Instance.Create(&participant).Error; err != nil {
		t.Fatalf("failed to join the claim: %v", err)
	}
	friend := secondClaimant(t, wishlist)
	w := patchPlan(t, wish.ID, partner.ID, `{"add_participants":["`+friend.ID.String()+`"]}`)
	if w.Code != 400 || parseWishBody(t, w)["error"] != "Only the person who organizes this claim can change it." {
		t.Errorf("co-buyer adding: status = %d; body=%s", w.Code, w.Body.String())
	}
	if isOnClaim(t, wish.ID, friend.ID) || isOnClaim(t, wish.ID, stranger.ID) {
		t.Errorf("someone was added")
	}
}

// On a list that hides its claimers, a refused add would tell the organizer
// who else is buying the wish, so nobody can be added while anyone else is.
// Once the list shows its claimers, or nobody else is buying, adding opens.
func TestClaimAddingClosesWhileHiddenClaimersBuy(t *testing.T) {
	setupControllersDB(t)
	silenceAddedMail(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wish.Quantity = 2
	if _, err := database.UpdateWishAndQuantityInDB(wish); err != nil {
		t.Fatalf("failed to raise the quantity: %v", err)
	}
	wishlist.HideClaimers = boolPtr(true)
	wishlist, err := database.UpdateWishlistInDB(wishlist)
	if err != nil {
		t.Fatalf("failed to hide claimers: %v", err)
	}
	friend := secondClaimant(t, wishlist)
	buyer := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	closed := func() bool {
		t.Helper()
		w := getCandidates(t, wish.ID, claimant.ID)
		if w.Code != 200 {
			t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
		}
		value, _ := parseWishBody(t, w)["adding_closed"].(bool)
		return value
	}

	// Nobody else is buying it: open, though claimers are hidden.
	if closed() {
		t.Errorf("adding closed with nobody else buying")
	}

	wishTestSeedClaim(t, wish.ID, buyer.ID)
	if !closed() {
		t.Errorf("adding open while a hidden claimer buys")
	}
	if got := candidateIDs(t, getCandidates(t, wish.ID, claimant.ID)); len(got) != 0 {
		t.Errorf("candidates = %v, want none while adding is closed", got)
	}
	for _, personID := range []uuid.UUID{friend.ID, buyer.ID} {
		w := patchPlan(t, wish.ID, claimant.ID, `{"add_participants":["`+personID.String()+`"]}`)
		if w.Code != 400 || parseWishBody(t, w)["error"] != cantAddToClaimMessage {
			t.Errorf("adding %v: status = %d; body=%s", personID, w.Code, w.Body.String())
		}
	}
	if isOnClaim(t, wish.ID, friend.ID) {
		t.Errorf("the friend was added")
	}

	// The list shows its claimers again: open.
	wishlist.HideClaimers = boolPtr(false)
	if _, err := database.UpdateWishlistInDB(wishlist); err != nil {
		t.Fatalf("failed to show claimers: %v", err)
	}
	if closed() {
		t.Errorf("adding closed on a list that shows its claimers")
	}
	if w := patchPlan(t, wish.ID, claimant.ID, `{"add_participants":["`+friend.ID.String()+`"]}`); w.Code != 200 {
		t.Errorf("adding the friend: status = %d; body=%s", w.Code, w.Body.String())
	}
}

// The e-mail names the organizer and a list both of them see.
func TestNotifyAddedToClaim(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	type sent struct {
		to, organizer string
		wishlist      uuid.UUID
	}
	var mails []sent
	original := sendAddedToClaimMail
	t.Cleanup(func() { sendAddedToClaimMail = original })
	sendAddedToClaimMail = func(user models.User, wish models.WishObject, wishlist models.WishlistUser, organizerName string) error {
		mails = append(mails, sent{user.ID.String(), organizerName, wishlist.ID})
		return original(user, wish, wishlist, organizerName)
	}

	_, claimant, wishlist, wish := claimSetup(t)
	friend := secondClaimant(t, wishlist)
	notifyAddedToClaim(wish.ID, claimant.ID, friend.ID)
	want := sent{friend.ID.String(), claimant.FirstName + " " + claimant.LastName, wishlist.ID}
	if len(mails) != 1 || mails[0] != want {
		t.Errorf("mails = %+v, want %+v", mails, want)
	}
	if got := srv.messageCount(); got != 1 {
		t.Errorf("sent %d e-mails, want one", got)
	}

	// Nothing for a wish that's gone, or someone sharing no list with the
	// organizer.
	notifyAddedToClaim(uuid.New(), claimant.ID, friend.ID)
	notifyAddedToClaim(wish.ID, claimant.ID, createTestUser(t).ID)
	if len(mails) != 1 {
		t.Errorf("mails = %+v, want no more", mails)
	}
}

// The e-mail to someone taken off a claim names the organizer and a list
// both of them see.
func TestNotifyRemovedFromClaim(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	type sent struct {
		to, organizer string
		wishlist      uuid.UUID
	}
	var mails []sent
	original := sendRemovedFromClaimMail
	t.Cleanup(func() { sendRemovedFromClaimMail = original })
	sendRemovedFromClaimMail = func(user models.User, wish models.WishObject, wishlist models.WishlistUser, organizerName string) error {
		mails = append(mails, sent{user.ID.String(), organizerName, wishlist.ID})
		return original(user, wish, wishlist, organizerName)
	}

	_, claimant, wishlist, wish := claimSetup(t)
	friend := secondClaimant(t, wishlist)
	notifyRemovedFromClaim(wish.ID, claimant.ID, friend.ID)
	want := sent{friend.ID.String(), claimant.FirstName + " " + claimant.LastName, wishlist.ID}
	if len(mails) != 1 || mails[0] != want {
		t.Errorf("mails = %+v, want %+v", mails, want)
	}
	if got := srv.messageCount(); got != 1 {
		t.Errorf("sent %d e-mails, want one", got)
	}

	notifyRemovedFromClaim(uuid.New(), claimant.ID, friend.ID)
	notifyRemovedFromClaim(wish.ID, claimant.ID, createTestUser(t).ID)
	if len(mails) != 1 {
		t.Errorf("mails = %+v, want no more", mails)
	}
}

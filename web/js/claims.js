// The "My claims" page: every live claim of the signed-in user, grouped by
// the wishlist (the occasion) they see it through, with a dialog to plan each
// gift with whoever is buying it with them. Below them are the gifts the user
// has given, and above them those only the user can say whether they gave.

// The claims as GET /claims last listed them, and the signed-in user.
var myClaims = [];
var claimsUserID = "";

// The user's claims that ended once someone who manages the wish said they
// got it or still want it, as GET /claims/given last listed them.
var givenGifts = [];
var unansweredGifts = [];

// The server's currency, which formatPrice reads; set from the claims listed.
var currency = "";
var currency_padding = true;
var currency_left = false;

function load_page(result) {
    var user_id = "";
    if(result !== false) {
        try {
            var login_data = JSON.parse(result);
            user_id = login_data.data.id;
            admin = login_data.data.admin;
        } catch {
            admin = false;
        }
        showAdminMenu(admin);
    }
    claimsUserID = user_id;

    var html = `
                ${modalMarkup()}

                <div class="" id="front-page">

                    <div class="module">
                        <div class="title">
                            ${t("My claims")}
                        </div>
                        <div class="text-body" style="text-align: center;">
                            ${t("The gifts you're buying, from every wishlist shared with you. Only you and the people buying with you can see this.")}
                        </div>
                    </div>

                    <div class="module claims" id="claims-box">
                        <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                            <img class="loading-icon" src="/assets/loading.svg" alt="">
                        </div>
                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("My claims");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        getMyClaims();
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// Loads both lists of claims, and draws the page once it has them.
function getMyClaims(onShown) {
    var waiting = 2;
    var loaded = function() {
        waiting--;
        if(waiting == 0) {
            clearResponse();
            placeClaims();
            if(onShown) {
                onShown();
            } else {
                openClaimFromHash();
            }
        }
    };
    sendClaimsRequest("get", "auth/claims", function(result) {
        myClaims = result.claims ? result.claims : [];
        loaded();
    });
    sendClaimsRequest("get", "auth/claims/given", function(result) {
        givenGifts = result.given ? result.given : [];
        unansweredGifts = result.unanswered ? result.unanswered : [];
        loaded();
    });
    return false;
}

function sendClaimsRequest(method, path, onDone, body) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }

            if(result.error) {
                error(translateAPIMessage(result.error));
            } else {
                onDone(result);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(body ? JSON.stringify(body) : null);
}

// What the signed-in user pays toward their claim of a listed wish, or
// null. Someone buying a gift alone pays all of it unless they say otherwise.
function ownContribution(entry) {
    return claimShareOf(ownClaimOf(entry), entry.wish, claimsUserID);
}

// Whether a wishlist's date has passed, as the API sorted the claims by.
function occasionPassed(wishlist) {
    return wishlist.expires && wishlist.date && new Date(Date.parse(wishlist.date)) < new Date();
}

// The prices on the page use the currency the server is set up with, which
// every wish carries.
function useCurrencyOf(entry) {
    currency = entry.wish.currency;
    currency_padding = entry.wish.currency_padding;
    currency_left = entry.wish.currency_left;
}

// Groups the claims by the wishlist they're seen through, in the API's order:
// coming occasions first, then those that don't expire, then past ones. A gift
// already given is listed among the given ones instead.
function claimOccasions() {
    var occasions = [];
    var byID = {};
    for(var i = 0; i < myClaims.length; i++) {
        var entry = myClaims[i];
        if(!ownClaimOf(entry) || isGiven(entry)) {
            continue;
        }
        var occasion = byID[entry.wishlist.id];
        if(!occasion) {
            occasion = {wishlist: entry.wishlist, entries: []};
            byID[entry.wishlist.id] = occasion;
            occasions.push(occasion);
        }
        occasion.entries.push(entry);
    }
    return occasions;
}

// Whether a live claim is of a gift its people have given.
function isGiven(entry) {
    var claim = ownClaimOf(entry);
    return claim !== null && claim.plan.progress === "given";
}

function placeClaims() {
    var box = document.getElementById("claims-box");
    var occasions = claimOccasions();
    var liveGiven = myClaims.filter(isGiven);
    var givenCount = liveGiven.length + givenGifts.length;

    if(occasions.length + givenCount + unansweredGifts.length == 0) {
        box.innerHTML = `<p class="text-body claims-empty">${t("You haven't claimed any wishes yet. Claim one on a wishlist shared with you, and it shows up here.")}</p>`;
        return;
    }
    useCurrencyOf(myClaims.concat(unansweredGifts, givenGifts)[0]);

    var html = "";
    if(unansweredGifts.length > 0) {
        html += `<section class="claim-occasion" aria-labelledby="unanswered-title">`;
        html += `<div class="claim-occasion-header">`;
        html += `<h2 class="title-two claim-occasion-title" id="unanswered-title">${t("Need an answer")}</h2>`;
        html += `<div class="text-body">${t("Only you know whether you gave these. Nobody else is told what you answer, except anyone buying with you.")}</div>`;
        html += `</div>`;
        for(var i = 0; i < unansweredGifts.length; i++) {
            html += unansweredCardHTML(unansweredGifts[i]);
        }
        html += `</section>`;
    }

    var past = "";
    var pastCount = 0;
    for(var i = 0; i < occasions.length; i++) {
        if(occasionPassed(occasions[i].wishlist)) {
            past += occasionHTML(occasions[i]);
            pastCount++;
        } else {
            html += occasionHTML(occasions[i]);
        }
    }
    if(pastCount > 0) {
        html += claimsFoldHTML("claims-past", tPlural(pastCount, "{count} past occasion", "{count} past occasions"), past);
    }

    if(givenCount > 0) {
        var given = "";
        for(var i = 0; i < liveGiven.length; i++) {
            given += claimCardHTML(liveGiven[i]);
        }
        for(var i = 0; i < givenGifts.length; i++) {
            given += givenCardHTML(givenGifts[i]);
        }
        html += claimsFoldHTML("claims-given", tPlural(givenCount, "{count} given gift", "{count} given gifts"), given);
    }
    box.innerHTML = html;
}

// A section of the page that starts out folded, and stays as the user left it
// when the page is drawn again.
function claimsFoldHTML(id, title, content) {
    var shown = document.getElementById(id);
    var html = `<details class="claims-past" id="${id}"${shown && shown.open ? " open" : ""}>`;
    html += `<summary class="title-two">${escapeHTML(title)}</summary>`;
    html += content;
    html += `</details>`;
    return html;
}

// The people a gift on an occasion is for: the owners of its wishes, which
// on a shared wishlist may be more than one.
function occasionRecipients(occasion) {
    var names = [];
    for(var i = 0; i < occasion.entries.length; i++) {
        var owner = occasion.entries[i].wish.owner_id;
        var name = owner.first_name + " " + owner.last_name;
        if(names.indexOf(name) < 0) {
            names.push(name);
        }
    }
    return names;
}

function occasionHTML(occasion) {
    var wishlist = occasion.wishlist;
    var headingID = "occasion-" + wishlist.id;

    var yourShare = 0;
    var anyShare = false;
    for(var i = 0; i < occasion.entries.length; i++) {
        var amount = ownContribution(occasion.entries[i]);
        if(typeof amount === "number") {
            yourShare += amount;
            anyShare = true;
        }
    }

    var html = `<section class="claim-occasion" aria-labelledby="${escapeHTML(headingID)}">`;
    html += `<div class="claim-occasion-header">`;
    html += `<h2 class="title-two claim-occasion-title" id="${escapeHTML(headingID)}"><a href="/wishlists/${encodeURIComponent(wishlist.id)}">${userText(wishlist.name)}</a></h2>`;
    html += `<div class="claim-occasion-meta">`;
    html += `<span class="text-body">${escapeHTML(t("For {names}", {names: joinNames(occasionRecipients(occasion))}))}</span>`;
    if(wishlist.expires && wishlist.date) {
        html += `<span class="wish-price" title="${t("Date")}">${escapeHTML(GetDateString(new Date(Date.parse(wishlist.date))))}</span>`;
    }
    if(anyShare) {
        html += `<span class="wish-price wish-quantity">${escapeHTML(t("Your share {amount}", {amount: plainPrice(yourShare)}))}</span>`;
    }
    html += `</div>`;
    html += `</div>`;

    for(var j = 0; j < occasion.entries.length; j++) {
        html += claimCardHTML(occasion.entries[j]);
    }
    html += `</section>`;
    return html;
}

function claimCardHTML(entry) {
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    var quantity = wish.quantity ? wish.quantity : 1;
    var planTitle = t("Plan this gift");

    var html = `<div class="wish-wrapper claim-card" id="claim-${escapeHTML(claim.id)}">`;
    html += `<div class="wish">`;

    html += `<div class="wish-updatedat">${progressPillHTML(claim.plan.progress)}</div>`;

    html += claimTitleHTML(claim, wish);

    html += `<div class="profile">`;
    html += `<button type="button" class="claim-plan-button" ${onClick('openClaimPlan', String(claim.id))}>${planTitle}</button>`;
    html += `<a class="profile-icon clickable icon-button" href="/wishlists/${encodeURIComponent(entry.wishlist.id)}" title="${t("Open wishlist")}" aria-label="${t("Open wishlist")}">`;
    html += `<img class="icon-img" src="/assets/arrow-right.svg" alt="">`;
    html += `</a>`;
    html += `</div>`;

    html += `</div>`;

    html += `<div class="claim-summary">`;
    if(isGiven(entry)) {
        html += givenSummaryHTML(entry);
    } else {
        html += `<p class="claim-summary-line">${escapeHTML(claimSentence(claim, quantity, claimsUserID))}</p>`;
    }
    html += claimNoteLineHTML(claim);
    html += `</div>`;

    html += `</div>`;
    return html;
}

function claimTitleHTML(claim, wish) {
    var html = `<div class="wish-title">`;
    html += `<div class="profile-icon"><img class="icon-img" src="/assets/gift.svg" alt=""></div>`;
    html += `<span class="wish-title-text">${userText(wish.name)}</span>`;
    // What the claim costs in all: the price the people buying it set, or
    // the wishlist's price for every unit they buy.
    var price = formatPrice(claimTotal(claim, wish));
    if(price) {
        html += `<span class="wish-price unselectable" title="${t("What it costs")}">${price}</span>`;
    }
    html += `</div>`;
    return html;
}

function claimNoteLineHTML(claim) {
    return claim.plan.note ? `<p class="claim-summary-note">${userText(claim.plan.note)}</p>` : "";
}

function claimRecipient(entry) {
    return t("For {names}", {names: isolate(entry.wish.owner_id.first_name + " " + entry.wish.owner_id.last_name)});
}

// Who gave a gift to whom, and the user's share of it.
function givenSummaryHTML(entry) {
    var html = `<p class="claim-summary-line">${escapeHTML(claimRecipient(entry))}</p>`;
    html += `<p class="claim-summary-line">${escapeHTML(givenSentence(ownClaimOf(entry)))}</p>`;
    var share = ownContribution(entry);
    if(typeof share === "number") {
        html += `<p class="claim-summary-line">${escapeHTML(t("Your share {amount}", {amount: plainPrice(share)}))}</p>`;
    }
    return html;
}

// "You and X gave this.", with how many when they gave more than one.
function givenSentence(claim) {
    var names = claimPeople(claim, claimsUserID).names;
    var params = {names: joinNames(names)};
    if(names.length == 0) {
        return claim.quantity > 1 ? tPlural(claim.quantity, "You gave {count} of these.", "You gave {count} of these.") : t("You gave this.");
    }
    return claim.quantity > 1 ? tPlural(claim.quantity, "You and {names} gave {count} of these.", "You and {names} gave {count} of these.", params) : t("You and {names} gave this.", params);
}

// The start of an archived claim's card, with when it was archived where a
// live claim shows its progress.
function archivedCardStartHTML(entry, actionsClass) {
    var html = `<div class="wish-wrapper claim-card" id="claim-${escapeHTML(ownClaimOf(entry).id)}">`;
    html += `<div class="wish">`;
    html += `<div class="wish-updatedat"><div class="wish-updatedat-date">${escapeHTML(GetDateString(new Date(Date.parse(entry.archived_at))))}</div></div>`;
    html += claimTitleHTML(ownClaimOf(entry), entry.wish);
    html += `<div class="profile${actionsClass ? " " + actionsClass : ""}">`;
    return html;
}

function givenCardHTML(entry) {
    var claim = ownClaimOf(entry);
    var html = archivedCardStartHTML(entry);
    html += `<button type="button" class="profile-icon clickable icon-button" title="${t("Remove from given gifts")}" aria-label="${t("Remove from given gifts")}" ${onClick('removeGift', String(claim.id), true)}>`;
    html += `<img class="icon-img" src="/assets/trash-2.svg" alt="">`;
    html += `</button>`;
    html += `</div>`;
    html += `</div>`;
    html += `<div class="claim-summary">${givenSummaryHTML(entry)}${claimNoteLineHTML(claim)}</div>`;
    html += `</div>`;
    return html;
}

// What became of the wish of an archived claim, and what that asks the user.
function unansweredQuestion(entry) {
    if(entry.reason === "received") {
        return t("Already received. Did you give it?");
    }
    if(entry.reason === "received_early") {
        return t("Marked as received, but it may have come from someone else. Did you give it?");
    }
    if(entry.wishlist) {
        return entry.can_restore ? t("Back on the list. Did you give it, or are you still giving it?") : t("Back on the list, but others have claimed it since. Did you give yours?");
    }
    return t("No longer on a list where you can claim it. Did you give it?");
}

// A gift whose wish was received, put back or taken off its wishlist while
// the user hadn't said they gave it, with their answer to pick.
function unansweredCardHTML(entry) {
    var claim = ownClaimOf(entry);
    var html = archivedCardStartHTML(entry, "claim-answers");
    html += `<button type="button" class="claim-plan-button" ${onClick('confirmGift', String(claim.id))}>${t("I gave this")}</button>`;
    if(entry.can_restore) {
        html += `<button type="button" class="claim-plan-button" ${onClick('keepGiving', String(claim.id))}>${t("Still giving it")}</button>`;
    }
    html += `<button type="button" class="claim-plan-button" ${onClick('removeGift', String(claim.id), false)}>${t("I didn't give it")}</button>`;
    if(entry.wishlist) {
        html += `<a class="profile-icon clickable icon-button" href="/wishlists/${encodeURIComponent(entry.wishlist.id)}" title="${t("Open wishlist")}" aria-label="${t("Open wishlist")}">`;
        html += `<img class="icon-img" src="/assets/arrow-right.svg" alt="">`;
        html += `</a>`;
    }
    html += `</div>`;
    html += `</div>`;
    html += `<div class="claim-summary">`;
    html += `<p class="claim-summary-line">${escapeHTML(claimRecipient(entry))}</p>`;
    html += `<p class="claim-summary-line">${escapeHTML(unansweredQuestion(entry))}</p>`;
    html += claimNoteLineHTML(claim);
    html += `</div>`;
    html += `</div>`;
    return html;
}

// Takes an archived claim out of a list and returns it, or null.
function takeGift(gifts, claimID) {
    for(var i = 0; i < gifts.length; i++) {
        if(ownClaimOf(gifts[i]).id === claimID) {
            return gifts.splice(i, 1)[0];
        }
    }
    return null;
}

function confirmGift(claimID) {
    sendClaimsRequest("post", "auth/claims/" + claimID + "/given", function() {
        clearResponse();
        var gift = takeGift(unansweredGifts, claimID);
        if(gift) {
            givenGifts.push(gift);
            givenGifts.sort(function(a, b) {
                return Date.parse(b.archived_at) - Date.parse(a.archived_at);
            });
        }
        placeClaims();
        focusAfterGift();
    });
    return false;
}

// Makes the claim live again, as it was, and loads the page's claims anew to
// show it under its occasion.
function keepGiving(claimID) {
    var gift = unansweredGifts.find(function(entry) { return ownClaimOf(entry).id === claimID; });
    if(!gift) {
        return false;
    }
    sendClaimsRequest("post", "auth/wishes/" + gift.wish.id + "/claim/restore", function(result) {
        getMyClaims(function() {
            success(translateAPIMessage(result.message));
            focusAfterGift();
        });
    }, {claim_id: claimID});
    return false;
}

function removeGift(claimID, ask) {
    if(ask && !confirm(t("Are you sure you want to remove this gift from your given gifts?"))) {
        return false;
    }
    sendClaimsRequest("delete", "auth/claims/" + claimID, function() {
        clearResponse();
        takeGift(unansweredGifts, claimID);
        takeGift(givenGifts, claimID);
        placeClaims();
        focusAfterGift();
    });
    return false;
}

// The card that had the focus is gone or has moved, so the focus goes to the
// next gift that needs an answer, or else to the given gifts.
function focusAfterGift() {
    var next = document.querySelector("section[aria-labelledby=unanswered-title] button") || document.querySelector("#claims-given > summary");
    if(next) {
        next.focus();
    }
}

// The listed wish whose claim has this ID, or null.
function claimEntry(claimID) {
    for(var i = 0; i < myClaims.length; i++) {
        var claim = ownClaimOf(myClaims[i]);
        if(claim && claim.id === claimID) {
            return myClaims[i];
        }
    }
    return null;
}

// Opens "Your claim" for the claim a link to /claims#claim-<id> names, as the
// front page's gifts to buy link to it.
function openClaimFromHash() {
    var prefix = "#claim-";
    if(window.location.hash.indexOf(prefix) !== 0) {
        return;
    }
    var claimID = decodeURIComponent(window.location.hash.substring(prefix.length));
    if(claimEntry(claimID)) {
        openClaimPlan(claimID);
    }
}

// Opens "Your claim" for a listed claim, redrawing the list once it changes.
function openClaimPlan(claimID) {
    var entry = claimEntry(claimID);
    if(!entry) {
        return false;
    }
    return openClaimDialog(entry, claimsUserID, {
        onSaved: function(claim) {
            for(var i = 0; i < myClaims.length; i++) {
                if(myClaims[i].wish.id === claim.wish.id) {
                    myClaims[i] = claim;
                }
            }
            placeClaims();
            focusClaimCard(claimID);
        },
        onLeft: function() {
            for(var i = 0; i < myClaims.length; i++) {
                if(myClaims[i].wish.id === entry.wish.id) {
                    myClaims.splice(i, 1);
                    break;
                }
            }
            placeClaims();
        }
    });
}

// Puts the focus back on a claim card's plan button, as the dialog it opened
// closes.
function focusClaimCard(claimID) {
    var card = document.getElementById("claim-" + claimID);
    // Marking a gift as given moves its card into a folded section.
    var fold = card ? card.closest("details") : null;
    if(fold) {
        fold.open = true;
    }
    var planButton = card ? card.querySelector("button.claim-plan-button") : null;
    if(planButton) {
        planButton.focus();
    }
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openClaimPlan,
    confirmGift,
    keepGiving,
    removeGift
});

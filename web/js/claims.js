// The "My claims" page: every live claim of the signed-in user, grouped by
// the wishlist (the occasion) they see it through, with a dialog to plan each
// gift with whoever is buying it with them.

// The claims as GET /claims last listed them, and the signed-in user.
var myClaims = [];
var claimsUserID = "";

// The server's currency, which formatPrice reads; set from the claims listed.
var currency = "";
var currency_padding = true;
var currency_left = false;

// The progress a claim moves through, in order.
var CLAIM_PROGRESS_STEPS = ["planned", "bought", "given"];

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
                <!-- The Modal -->
                <div id="myModal" class="modal closed">
                    <button type="button" class="close" aria-label="${t("Close")}" data-on-click="toggleModal">&times;</button>
                    <div class="modalContent" id="modalContent">
                    </div>
                    <div id="caption"></div>
                </div>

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

function getMyClaims() {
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
                clearResponse();
                myClaims = result.claims ? result.claims : [];
                placeClaims();
                openClaimFromHash();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/claims");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// The caller's own claim of a listed wish: the one the API filled the plan in
// on.
function ownClaimOf(entry) {
    var claims = entry.wish.wishclaim ? entry.wish.wishclaim : [];
    for(var i = 0; i < claims.length; i++) {
        if(claims[i].plan) {
            return claims[i];
        }
    }
    return null;
}

// What the signed-in user pays toward a claim, or null.
function ownContribution(claim) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    for(var i = 0; i < contributions.length; i++) {
        if(contributions[i].user.id === claimsUserID) {
            return contributions[i].amount;
        }
    }
    return null;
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
// coming occasions first, then those that don't expire, then past ones.
function claimOccasions() {
    var occasions = [];
    var byID = {};
    for(var i = 0; i < myClaims.length; i++) {
        var entry = myClaims[i];
        if(!ownClaimOf(entry)) {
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

function placeClaims() {
    var box = document.getElementById("claims-box");
    var occasions = claimOccasions();

    if(occasions.length == 0) {
        box.innerHTML = `<p class="text-body claims-empty">${t("You haven't claimed any wishes yet. Claim one on a wishlist shared with you, and it shows up here.")}</p>`;
        return;
    }
    useCurrencyOf(occasions[0].entries[0]);

    var coming = "";
    var past = "";
    var pastCount = 0;
    for(var i = 0; i < occasions.length; i++) {
        if(occasionPassed(occasions[i].wishlist)) {
            past += occasionHTML(occasions[i]);
            pastCount++;
        } else {
            coming += occasionHTML(occasions[i]);
        }
    }

    var html = coming;
    if(pastCount > 0) {
        html += `<details class="claims-past">`;
        html += `<summary class="title-two">${escapeHTML(tPlural(pastCount, "{count} past occasion", "{count} past occasions"))}</summary>`;
        html += past;
        html += `</details>`;
    }
    box.innerHTML = html;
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
        var amount = ownContribution(ownClaimOf(occasion.entries[i]));
        if(typeof amount === "number") {
            yourShare += amount;
            anyShare = true;
        }
    }

    var html = `<section class="claim-occasion" aria-labelledby="${escapeHTML(headingID)}">`;
    html += `<div class="claim-occasion-header">`;
    html += `<h2 class="title-two claim-occasion-title" id="${escapeHTML(headingID)}"><a href="/wishlists/${encodeURIComponent(wishlist.id)}">${escapeHTML(wishlist.name)}</a></h2>`;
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

// An amount in the server's currency as plain text, for text that is
// escaped as a whole: formatPrice returns HTML, and shows nothing for 0.
function plainPrice(amount) {
    var number = formatNumber(amount);
    if(typeof currency !== "string" || currency === "") {
        return number;
    }
    var space = currency_padding ? " " : "";
    return currency_left ? currency + space + number : number + space + currency;
}

function progressLabel(progress) {
    if(progress === "bought") {
        return t("Bought");
    } else if(progress === "given") {
        return t("Given");
    }
    return t("Planned");
}

function progressPillHTML(progress) {
    var known = CLAIM_PROGRESS_STEPS.indexOf(progress) >= 0 ? progress : "planned";
    return `<span class="claim-progress claim-progress-${known}">${escapeHTML(progressLabel(known))}</span>`;
}

function claimCardHTML(entry) {
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    var quantity = wish.quantity ? wish.quantity : 1;
    var planTitle = t("Plan this gift");

    var html = `<div class="wish-wrapper claim-card" id="claim-${escapeHTML(claim.id)}">`;
    html += `<div class="wish">`;

    html += `<div class="wish-updatedat">${progressPillHTML(claim.plan.progress)}</div>`;

    html += `<div class="wish-title">`;
    html += `<div class="profile-icon"><img class="icon-img" src="/assets/gift.svg" alt=""></div>`;
    html += `<span class="wish-title-text">${escapeHTML(wish.name)}</span>`;
    var price = formatPrice(wish.price);
    if(price) {
        html += `<span class="wish-price unselectable" title="${t("Price")}">${price}</span>`;
    }
    html += `</div>`;

    html += `<div class="profile">`;
    html += `<button type="button" class="profile-icon clickable icon-button" title="${planTitle}" aria-label="${planTitle}" ${onClick('openClaimPlan', String(claim.id))}>`;
    html += `<img class="icon-img" src="/assets/clipboard.svg" alt="">`;
    html += `</button>`;
    html += `<a class="profile-icon clickable icon-button" href="/wishlists/${encodeURIComponent(entry.wishlist.id)}" title="${t("Open wishlist")}" aria-label="${t("Open wishlist")}">`;
    html += `<img class="icon-img" src="/assets/arrow-right.svg" alt="">`;
    html += `</a>`;
    html += `</div>`;

    html += `</div>`;

    html += `<div class="claim-summary">`;
    html += `<p class="claim-summary-line">${escapeHTML(claimSentence(claim, quantity, claimsUserID))}</p>`;
    if(claim.plan.note) {
        html += `<p class="claim-summary-note">${escapeHTML(claim.plan.note)}</p>`;
    }
    html += `</div>`;

    html += `</div>`;
    return html;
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

// Opens the plan of the claim a link to /claims#claim-<id> names, as the
// wishlist page's claim dialog links to it.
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

function openClaimPlan(claimID) {
    var entry = claimEntry(claimID);
    if(!entry) {
        return;
    }
    useCurrencyOf(entry);
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    var plan = claim.plan;
    var quantity = wish.quantity ? wish.quantity : 1;
    var recipient = wish.owner_id.first_name + " " + wish.owner_id.last_name;
    var own = ownContribution(claim);

    var html = `<form action="" class="claim-plan-form" ${onSubmit('saveClaimPlan', String(wish.id), String(claim.id))}>`;
    html += `<div class="title-two wish-form-title">${t("Plan this gift")}</div>`;
    html += `<p class="text-body claim-plan-intro">${escapeHTML(t("“{name}” for {recipient}.", {name: wish.name, recipient: recipient}) + " " + claimSentence(claim, quantity, claimsUserID))}</p>`;

    html += `<div class="form-label" id="claim-progress-label">${t("Progress")}</div>`;
    html += `<div class="button-grouping claim-progress-track" role="group" aria-labelledby="claim-progress-label">`;
    for(var i = 0; i < CLAIM_PROGRESS_STEPS.length; i++) {
        var step = CLAIM_PROGRESS_STEPS[i];
        var border = i < CLAIM_PROGRESS_STEPS.length - 1 ? " button-grouping-part-border" : "";
        html += `<button type="button" class="button-grouping-part${border}" id="claim-progress-${step}" aria-pressed="false" ${onClick('chooseClaimProgress', step)}>${escapeHTML(progressLabel(step))}</button>`;
    }
    html += `</div>`;
    html += `<input type="hidden" id="claim_progress" value="${escapeHTML(plan.progress)}">`;

    html += `<label class="form-label" for="claim_note">${t("Note for everyone buying this")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<textarea id="claim_note" name="claim_note" rows="3" maxlength="1000" autocomplete="off">${escapeHTML(plan.note)}</textarea>`;

    html += `<label class="form-label" for="claim_share">${t("Your share")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<input type="number" id="claim_share" name="claim_share" min="0" step="0.01" inputmode="decimal" autocomplete="off" value="${typeof own === "number" ? escapeHTML(String(own)) : ""}" aria-describedby="claim-share-hint">`;
    html += `<p class="form-hint" id="claim-share-hint">${t("What you pay toward this gift. Everyone buying it sees it.")}</p>`;

    html += claimSharesHTML(wish, claim);

    html += `<div class="alert alert-danger form-error" id="claim-plan-error" role="alert" style="display: none;"></div>`;
    html += `<button type="submit" id="claim-plan-submit">${t("Save plan")}</button>`;
    html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>`;
    html += `</form>`;

    toggleModal(html);
    chooseClaimProgress(plan.progress);
    return false;
}

// Who pays what toward a claim, and how much of the gift's price that covers
// when it has one. Only shown when there is more than the caller to list or a
// price to cover.
function claimSharesHTML(wish, claim) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    var total = typeof wish.price === "number" && wish.price > 0 ? wish.price * claim.quantity : 0;
    if(contributions.length < 2 && total === 0) {
        return "";
    }

    var covered = 0;
    var html = `<div class="form-label" id="claim-shares-label">${t("Who pays what")}</div>`;
    html += `<ul class="claim-shares" aria-labelledby="claim-shares-label">`;
    for(var i = 0; i < contributions.length; i++) {
        var person = contributions[i];
        var name = person.user.id === claimsUserID ? t("You") : claimPersonName(person.user);
        html += `<li class="claim-shares-row"><span>${escapeHTML(name)}</span>`;
        if(typeof person.amount === "number") {
            covered += person.amount;
            html += `<span class="wish-price">${escapeHTML(plainPrice(person.amount))}</span>`;
        } else {
            html += `<span class="claim-shares-unset">${t("Not set")}</span>`;
        }
        html += `</li>`;
    }
    html += `</ul>`;
    if(total > 0) {
        html += `<p class="form-hint">${escapeHTML(t("{covered} of {total} covered.", {covered: plainPrice(covered), total: plainPrice(total)}))}</p>`;
    }
    return html;
}

// A person on a claim by name, or "Someone" for one hidden from the viewer.
function claimPersonName(user) {
    if(user.first_name === "Hidden" && user.last_name === "User") {
        return t("Someone");
    }
    return user.first_name + " " + user.last_name;
}

// Marks a step of the progress track as the claim's progress: it and the
// steps before it read as reached, so the control reads as one track.
function chooseClaimProgress(progress) {
    var chosen = CLAIM_PROGRESS_STEPS.indexOf(progress);
    if(chosen < 0) {
        chosen = 0;
    }
    for(var i = 0; i < CLAIM_PROGRESS_STEPS.length; i++) {
        var button = document.getElementById("claim-progress-" + CLAIM_PROGRESS_STEPS[i]);
        if(!button) {
            continue;
        }
        button.classList.toggle("claim-progress-reached", i < chosen);
        button.classList.toggle("claim-progress-current", i == chosen);
        button.setAttribute("aria-pressed", i == chosen ? "true" : "false");
    }
    document.getElementById("claim_progress").value = CLAIM_PROGRESS_STEPS[chosen];
}

function showClaimPlanError(message) {
    var errorBox = document.getElementById("claim-plan-error");
    errorBox.textContent = message;
    errorBox.style.display = "block";
    errorBox.scrollIntoView({ block: "nearest" });
}

function saveClaimPlan(wishID, claimID) {
    var submit = document.getElementById("claim-plan-submit");
    if(submit.disabled) {
        return false;
    }
    document.getElementById("claim-plan-error").style.display = "none";

    var entry = claimEntry(claimID);
    var own = entry ? ownContribution(ownClaimOf(entry)) : null;
    var body = {
        "progress": document.getElementById("claim_progress").value,
        "note": document.getElementById("claim_note").value
    };
    var shareInput = document.getElementById("claim_share");
    var shareText = shareInput.value.trim();
    if(shareText === "") {
        if(!shareInput.validity.valid) {
            showClaimPlanError(t("Write your share as a number, such as 250."));
            shareInput.focus();
            return false;
        } else if(typeof own === "number") {
            body.clear_contribution = true;
        }
    } else {
        var share = parseFloat(shareText);
        if(isNaN(share) || share < 0) {
            showClaimPlanError(t("Your share must be zero or more."));
            shareInput.focus();
            return false;
        }
        body.contribution = share;
    }

    submit.disabled = true;
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showClaimPlanError(t("Could not reach API."));
                submit.disabled = false;
                return;
            }

            if(result.error) {
                showClaimPlanError(translateAPIMessage(result.error));
                submit.disabled = false;
                if(result.field === "note") {
                    document.getElementById("claim_note").focus();
                } else if(result.field === "contribution") {
                    shareInput.focus();
                }
            } else {
                for(var i = 0; i < myClaims.length; i++) {
                    if(myClaims[i].wish.id === result.claim.wish.id) {
                        myClaims[i] = result.claim;
                    }
                }
                toggleModal(false);
                placeClaims();
                success(translateAPIMessage(result.message));
                var card = document.getElementById("claim-" + claimID);
                var planButton = card ? card.querySelector("button.icon-button") : null;
                if(planButton) {
                    planButton.focus();
                }
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("PATCH", api_url + "auth/wishes/" + wishID + "/claim/plan");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify(body));
    return false;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openClaimPlan,
    chooseClaimProgress,
    saveClaimPlan
});

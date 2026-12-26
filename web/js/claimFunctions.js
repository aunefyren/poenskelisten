// The claim dialogs the wishlist page and the "My claims" page share: "Your
// claim", one place for everything about a claim you're on (how many it
// covers and whether others can chip in, for its organizer; its progress,
// note and who pays what, for everyone on it; and unclaiming or leaving it),
// and the fields that claiming or chipping in start the plan with. Prices use
// the page's currency, currency_padding and currency_left.

// The progress a claim moves through, in order.
var CLAIM_PROGRESS_STEPS = ["planned", "bought", "given"];

// The "Your claim" dialog open now: the claim as GET /wishes/:id/claim or
// GET /claims returns it (entry), the signed-in user, the values it opened
// with, and the page's options (see openClaimDialog).
var claimDialog = null;

// The caller's own claim of a wish as the claim endpoints return it: the one
// the API filled the plan in on.
function ownClaimOf(entry) {
    var claims = entry.wish.wishclaim ? entry.wish.wishclaim : [];
    for(var i = 0; i < claims.length; i++) {
        if(claims[i].plan) {
            return claims[i];
        }
    }
    return null;
}

// What a user pays toward a claim, or null.
function claimContributionOf(claim, userID) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    for(var i = 0; i < contributions.length; i++) {
        if(contributions[i].user.id === userID) {
            return contributions[i].amount;
        }
    }
    return null;
}

// What a claim costs the people on it in all: the price they set, or else
// the wish's price for every unit the claim covers. 0 when neither is known.
function claimTotal(claim, wish) {
    if(claim.plan && typeof claim.plan.price === "number" && claim.plan.price > 0) {
        return claim.plan.price;
    }
    return typeof wish.price === "number" && wish.price > 0 ? wish.price * claim.quantity : 0;
}

// What a user pays toward a claim as the page shows it: the amount they set,
// or the whole cost when they're buying it alone and haven't said. That
// isn't saved, so it doesn't go stale when someone joins. null when unknown.
function claimShareOf(claim, wish, userID) {
    var amount = claimContributionOf(claim, userID);
    if(typeof amount === "number") {
        return amount;
    }
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    var total = claimTotal(claim, wish);
    if(contributions.length === 1 && total > 0) {
        return total;
    }
    return null;
}

// An amount in the server's currency as plain text, for text that is
// escaped as a whole: formatPrice returns HTML, and shows nothing for 0.
function plainPrice(amount) {
    var number = formatNumber(amount);
    if(typeof currency !== "string" || currency === "") {
        return number;
    }
    var space = currency_padding ? " " : "";
    return isolateLTR(currency_left ? currency + space + number : number + space + currency);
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

// A person on a claim by name, or "Someone" for one hidden from the viewer.
function claimPersonName(user) {
    if(user.first_name === "Hidden" && user.last_name === "User") {
        return t("Someone");
    }
    return user.first_name + " " + user.last_name;
}

// How many the caller is buying and whether others can chip in, for a new
// claim or its organizer. settings is {units, most, open}: the units the claim
// covers, the most it may, and whether others can chip in now. The number is
// only asked for when the claim may cover more than one.
function claimSettingsHTML(settings) {
    var html = '';
    if(settings.most > 1) {
        html += `<label class="form-label" for="claim_quantity">${t("How many are you buying?")}</label>`;
        html += `<input type="number" id="claim_quantity" name="claim_quantity" min="1" max="${settings.most}" step="1" value="${settings.units}" autocomplete="off" required aria-describedby="claim-quantity-hint" ${onInput('refreshClaimBudget')}>`;
        html += `<p class="form-hint" id="claim-quantity-hint">${escapeHTML(tPlural(settings.most, "You can buy up to {count}.", "You can buy up to {count}."))}</p>`;
    }
    html += `<div class="form-check">`;
    html += `<input class="clickable" type="checkbox" id="claim_open_to_join" aria-describedby="claim-open-hint"${settings.open ? " checked" : ""}>`;
    html += `<label for="claim_open_to_join" class="clickable">${t("Others can chip in")}</label>`;
    html += `</div>`;
    html += `<p class="form-hint" id="claim-open-hint">${t("Others who can claim this wish can join you and share the cost.")}</p>`;
    return html;
}

// The note everyone on a claim shares.
function claimNoteHTML(note) {
    var html = `<label class="form-label" for="claim_note">${t("Note for everyone buying this")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<textarea id="claim_note" name="claim_note" rows="3" maxlength="1000" autocomplete="off">${escapeHTML(note)}</textarea>`;
    return html;
}

// What the caller pays toward a claim, or null for nothing set.
function claimShareHTML(share) {
    var html = `<label class="form-label" for="claim_share">${t("Your share")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<input type="number" id="claim_share" name="claim_share" min="0" step="0.01" inputmode="decimal" autocomplete="off" value="${typeof share === "number" ? escapeHTML(String(share)) : ""}" aria-describedby="claim-share-hint">`;
    html += `<p class="form-hint" id="claim-share-hint">${t("What you pay toward this gift. Everyone buying it sees it.")}</p>`;
    return html;
}

// The error box and buttons that end every claim dialog.
function claimDialogButtonsHTML(submitText) {
    var html = `<div class="alert alert-danger form-error" id="claim-dialog-error" role="alert" style="display: none;"></div>`;
    html += `<button type="submit" id="claim-dialog-submit">${escapeHTML(submitText)}</button>`;
    html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>`;
    return html;
}

function showClaimDialogError(message) {
    var errorBox = document.getElementById("claim-dialog-error");
    if(!errorBox) {
        error(message);
        return;
    }
    errorBox.textContent = message;
    errorBox.style.display = "block";
    errorBox.scrollIntoView({ block: "nearest" });
}

// Reads the claim dialog's fields into body as the API names them. Only the
// fields the dialog has are read; with previous, only the ones that differ
// from it are. It returns false, having shown why, when one can't be sent.
function readClaimFields(body, previous) {
    var errorBox = document.getElementById("claim-dialog-error");
    if(errorBox) {
        errorBox.style.display = "none";
    }

    var quantityInput = document.getElementById("claim_quantity");
    if(quantityInput) {
        var units = parseInt(quantityInput.value, 10);
        if(isNaN(units) || units < 1 || !quantityInput.validity.valid) {
            showClaimDialogError(tPlural(parseInt(quantityInput.max, 10), "Choose how many you are buying, from 1 to {count}.", "Choose how many you are buying, from 1 to {count}."));
            quantityInput.focus();
            return false;
        }
        if(!previous || units !== previous.units) {
            body.quantity = units;
        }
    }

    var openInput = document.getElementById("claim_open_to_join");
    if(openInput && (!previous || openInput.checked !== previous.open)) {
        body.open_to_join = openInput.checked;
    }

    var progressInput = document.getElementById("claim_progress");
    if(progressInput && (!previous || progressInput.value !== previous.progress)) {
        body.progress = progressInput.value;
    }

    var noteInput = document.getElementById("claim_note");
    if(noteInput && (!previous || noteInput.value.trim() !== previous.note)) {
        body.note = noteInput.value;
    }

    var shareInput = document.getElementById("claim_share");
    if(!shareInput) {
        return true;
    }
    var shareText = shareInput.value.trim();
    var hadShare = previous && typeof previous.share === "number";
    if(shareText === "") {
        if(!shareInput.validity.valid) {
            showClaimDialogError(t("Write your share as a number, such as 250."));
            shareInput.focus();
            return false;
        } else if(hadShare) {
            body.clear_contribution = true;
        }
    } else {
        var share = parseFloat(shareText);
        if(isNaN(share) || share < 0) {
            showClaimDialogError(t("Your share must be zero or more."));
            shareInput.focus();
            return false;
        }
        if(!previous || share !== previous.share) {
            body.contribution = share;
        }
    }
    return true;
}

// Puts the focus on the field an API error names, if the dialog has it.
function focusClaimField(field) {
    var ids = {"quantity": "claim_quantity", "note": "claim_note", "contribution": "claim_share", "price": "claim_price", "participants": "claim_add_person"};
    var input = ids[field] ? document.getElementById(ids[field]) : null;
    if(!input && (field === "contribution" || field === "contributions")) {
        input = document.querySelector(".claim-share-amount");
    }
    if(input) {
        input.focus();
    }
}

// Sends a claim dialog's request to /auth/wishes/:id<path>. Errors stay in
// the open dialog; onDone(result) runs on success.
function sendClaimDialog(method, wishID, path, body, onDone) {
    var submit = document.getElementById("claim-dialog-submit");
    if(submit && submit.disabled) {
        return false;
    }
    if(submit) {
        submit.disabled = true;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            console.log(e +' - Response: ' + this.responseText);
            showClaimDialogError(t("Could not reach API."));
            if(submit) {
                submit.disabled = false;
            }
            return;
        }

        if(result.error) {
            showClaimDialogError(translateAPIMessage(result.error));
            if(submit) {
                submit.disabled = false;
            }
            focusClaimField(result.field);
        } else {
            onDone(result);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + "auth/wishes/" + wishID + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify(body));
    return false;
}

// How many units of a wish no claim covers yet, as the claims on it say.
function claimUnitsLeft(wish) {
    var quantity = wish.quantity ? wish.quantity : 1;
    var claimed = 0;
    var claims = wish.wishclaim ? wish.wishclaim : [];
    for(var i = 0; i < claims.length; i++) {
        claimed += claims[i].quantity ? claims[i].quantity : 1;
    }
    return Math.max(quantity - claimed, 0);
}

// Opens "Your claim" for a claim as GET /wishes/:id/claim or GET /claims
// returns it. options.onSaved(claim) runs once it is saved, with the claim as
// the API returns it then, and options.onLeft(result) once the user has
// unclaimed or left, with the API's answer. options.wishlistID is the
// wishlist to unclaim through, whose wishes that answer lists; left out, the
// server picks one.
function openClaimDialog(entry, userID, options) {
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    if(!claim) {
        return false;
    }
    if(typeof wish.currency === "string") {
        currency = wish.currency;
        currency_padding = wish.currency_padding;
        currency_left = wish.currency_left;
    }
    var quantity = wish.quantity ? wish.quantity : 1;
    var organizer = claim.user.id === userID;
    var settings = organizer ? {units: claim.quantity, most: quantity > 1 ? claim.quantity + claimUnitsLeft(wish) : 1, open: !!claim.open_to_join} : null;
    claimDialog = {
        entry: entry,
        userID: userID,
        options: options,
        previous: {
            units: claim.quantity,
            open: !!claim.open_to_join,
            progress: claim.plan.progress,
            note: claim.plan.note,
            price: typeof claim.plan.price === "number" ? claim.plan.price : null
        },
        budget: newClaimBudget(wish, claim, userID, organizer)
    };
    var recipient = wish.owner_id.first_name + " " + wish.owner_id.last_name;

    var html = `<form action="" class="claim-dialog" ${onSubmit('saveClaimDialog')}>`;
    html += `<div class="title-two">${t("Your claim")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${escapeHTML(t("“{name}” for {recipient}.", {name: isolate(wish.name), recipient: isolate(recipient)}) + " " + claimSentence(claim, quantity, userID))}</p>`;

    if(settings) {
        html += claimSettingsHTML(settings);
    }

    html += `<div class="form-label" id="claim-progress-label">${t("Progress")}</div>`;
    html += `<div class="button-grouping claim-progress-track" role="group" aria-labelledby="claim-progress-label">`;
    for(var i = 0; i < CLAIM_PROGRESS_STEPS.length; i++) {
        var step = CLAIM_PROGRESS_STEPS[i];
        var border = i < CLAIM_PROGRESS_STEPS.length - 1 ? " button-grouping-part-border" : "";
        html += `<button type="button" class="button-grouping-part${border}" id="claim-progress-${step}" aria-pressed="false" ${onClick('chooseClaimProgress', step)}>${escapeHTML(progressLabel(step))}</button>`;
    }
    html += `</div>`;
    html += `<input type="hidden" id="claim_progress" value="${escapeHTML(claim.plan.progress)}">`;

    html += claimNoteHTML(claim.plan.note);
    html += claimBudgetHTML(wish, claim);
    html += claimDialogButtonsHTML(t("Save"));
    html += `</form>`;

    html += `<div class="claim-dialog-leave">`;
    html += `<button type="button" class="button-danger" ${onClick('leaveClaimDialog')}>${organizer ? t("Unclaim") : t("Leave this claim")}</button>`;
    html += `</div>`;

    toggleModal(html);
    chooseClaimProgress(claim.plan.progress);
    refreshClaimBudget();
    if(organizer) {
        loadClaimCandidates(wish.id);
    }
    return false;
}

// The ID the API gives someone on a claim who is hidden from the viewer.
var HIDDEN_USER_ID = "00000000-0000-0000-0000-000000000000";

// Rounds an amount to whole cents, the most the price fields take.
function roundCents(amount) {
    return Math.round(amount * 100) / 100;
}

// "Who pays what" in "Your claim": everyone on the claim and what each pays,
// as the dialog has them now. A row is editable when the viewer may change
// its amount (their own, or anyone's they can see when they organize the
// claim), fixed once it has an amount someone chose, and added when the
// organizer put the person on the claim in this dialog. Rows that aren't
// fixed are filled in with what's left of the cost once something changes,
// so splitting a gift is typing one or two amounts.
function newClaimBudget(wish, claim, userID, organizer) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    var rows = [];
    for(var i = 0; i < contributions.length; i++) {
        var person = contributions[i];
        var id = person.user.id && person.user.id !== HIDDEN_USER_ID ? person.user.id : null;
        var amount = typeof person.amount === "number" ? person.amount : null;
        rows.push({
            id: id,
            user: person.user,
            editable: organizer ? id !== null : id === userID,
            removable: organizer && id !== null && id !== userID,
            amount: amount,
            original: amount,
            fixed: amount !== null,
            invalid: false,
            added: false
        });
    }
    return {
        wish: wish,
        claim: claim,
        userID: userID,
        organizer: organizer,
        rows: rows,
        removed: [],
        candidates: [],
        addingClosed: false,
        touched: false
    };
}

// A person on the claim by name, "You" for the viewer.
function claimRowName(budget, row) {
    return row.id === budget.userID ? t("You") : claimPersonName(row.user);
}

// The units the claim covers as the dialog has them.
function claimBudgetUnits(budget) {
    var input = document.getElementById("claim_quantity");
    var units = input ? parseInt(input.value, 10) : NaN;
    return isNaN(units) || units < 1 ? budget.claim.quantity : units;
}

// What the wishlist says the units the claim covers cost, or 0.
function claimWishTotal(budget) {
    var price = budget.wish.price;
    return typeof price === "number" && price > 0 ? price * claimBudgetUnits(budget) : 0;
}

// What the gift costs as the dialog has it: the price written in it, or the
// wishlist's.
function claimBudgetTotal(budget) {
    var input = document.getElementById("claim_price");
    var price = input ? parseFloat(input.value) : NaN;
    if(!isNaN(price) && price > 0) {
        return price;
    }
    return claimWishTotal(budget);
}

// A share as a percentage of total, as the field shows it.
function claimPercentText(amount, total) {
    if(typeof amount !== "number" || !(total > 0)) {
        return "";
    }
    return String(Math.round(amount / total * 1000) / 10);
}

// The hint under "What it costs". A price written in it is for the whole
// claim, so once the units change it says the price didn't follow them.
function claimPriceHint(budget) {
    var input = document.getElementById("claim_price");
    if(input && input.value.trim() !== "" && claimBudgetUnits(budget) !== budget.claim.quantity) {
        return t("What you pay for all of them. It stays as you wrote it when you change how many.");
    }
    var wishTotal = claimWishTotal(budget);
    if(wishTotal > 0) {
        return t("What you pay for it in all. Leave it empty to go by the wishlist's price, {price}.", {price: plainPrice(wishTotal)});
    }
    return t("What you pay for it in all. The wishlist doesn't say what it costs.");
}

// What it costs and who pays what, for "Your claim".
function claimBudgetHTML(wish, claim) {
    var budget = claimDialog.budget;
    var price = typeof claim.plan.price === "number" ? String(claim.plan.price) : "";
    var wishTotal = claimWishTotal(budget);

    var html = `<label class="form-label" for="claim_price">${t("What it costs")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<input type="number" id="claim_price" name="claim_price" min="0.01" step="0.01" inputmode="decimal" autocomplete="off" value="${escapeHTML(price)}" placeholder="${wishTotal > 0 ? escapeHTML(String(roundCents(wishTotal))) : ""}" aria-describedby="claim-price-hint" ${onInput('refreshClaimBudget', true)}>`;
    html += `<p class="form-hint" id="claim-price-hint">${escapeHTML(claimPriceHint(budget))}</p>`;

    html += `<div class="form-label" id="claim-shares-label">${t("Who pays what")}</div>`;
    html += `<ul class="claim-shares" id="claim-shares" aria-labelledby="claim-shares-label">${claimShareRowsHTML(budget)}</ul>`;
    html += `<div class="claim-coverage" id="claim-coverage" aria-hidden="true"></div>`;
    html += `<p class="form-hint" id="claim-coverage-text" aria-live="polite"></p>`;

    if(budget.organizer) {
        html += `<button type="button" class="button-secondary claim-split-button" id="claim-split" hidden ${onClick('splitClaimEvenly')}>${t("Split evenly")}</button>`;
        html += `<div class="claim-add" id="claim-add" hidden>`;
        html += `<label class="form-label" for="claim_add_person">${t("Add someone buying it with you")}</label>`;
        html += `<div class="claim-add-row">`;
        html += `<select id="claim_add_person" name="claim_add_person" aria-describedby="claim-add-hint"></select>`;
        html += `<button type="button" class="icon-button claim-add-button" title="${t("Add to this claim")}" aria-label="${t("Add to this claim")}" ${onClick('addClaimPerson')}><img class="icon-img" src="/assets/user-plus.svg" alt=""></button>`;
        html += `</div>`;
        html += `<p class="form-hint" id="claim-add-hint">${t("They're on the claim once you save, and can see and change its plan.")}</p>`;
        html += `</div>`;
        html += `<p class="form-hint" id="claim-add-closed" hidden>${t("You can't add people while someone else is buying this, as the wishlist hides who claims. Let others chip in instead.")}</p>`;
    }
    return html;
}

function claimShareRowsHTML(budget) {
    var html = "";
    for(var i = 0; i < budget.rows.length; i++) {
        html += claimShareRowHTML(budget, budget.rows[i], i);
    }
    return html;
}

function claimShareRowHTML(budget, row, index) {
    var name = claimRowName(budget, row);
    var html = `<li class="claim-shares-row${row.editable ? " claim-shares-row-edit" : ""}">`;
    html += `<span class="claim-shares-name">${userText(name)}</span>`;
    html += `<span class="claim-shares-fields">`;
    if(row.editable) {
        var own = row.id === budget.userID;
        var amountLabel = own ? t("Your share") : t("{name}'s share", {name: isolate(name)});
        var percentLabel = own ? t("Your share in percent") : t("{name}'s share in percent", {name: isolate(name)});
        html += `<input type="number" class="claim-share-amount" id="claim-share-amount-${index}" min="0" step="0.01" inputmode="decimal" autocomplete="off" value="${row.amount !== null ? escapeHTML(String(row.amount)) : ""}" aria-label="${escapeHTML(amountLabel)}" ${onInput('changeClaimShareAmount', index)}>`;
        html += `<span class="claim-share-percent">`;
        html += `<input type="number" class="claim-share-percent-input" id="claim-share-percent-${index}" min="0" max="100" step="any" inputmode="decimal" autocomplete="off" aria-label="${escapeHTML(percentLabel)}" ${onInput('changeClaimSharePercent', index)}>`;
        html += `<span class="claim-share-percent-sign" aria-hidden="true">%</span>`;
        html += `</span>`;
        if(row.removable) {
            var removeLabel = t("Take {name} off this claim", {name: isolate(name)});
            html += `<button type="button" class="icon-button claim-share-remove" title="${escapeHTML(removeLabel)}" aria-label="${escapeHTML(removeLabel)}" ${onClick('removeClaimPerson', index)}><img class="icon-img" src="/assets/user-minus.svg" alt=""></button>`;
        } else if(budget.organizer) {
            html += `<span class="claim-share-remove-spacer" aria-hidden="true"></span>`;
        }
    } else {
        if(row.amount !== null) {
            html += `<span class="wish-price">${escapeHTML(plainPrice(row.amount))}</span>`;
        } else {
            html += `<span class="claim-shares-unset">${t("Not set")}</span>`;
        }
        html += `<span class="claim-shares-percent" id="claim-share-percent-text-${index}"></span>`;
    }
    html += `</span>`;
    html += `</li>`;
    return html;
}

// Brings the budget's fields, its bar and its sentence up to date. With
// touched, the user just changed something (the price, how many), so rows
// nobody has given an amount are filled in with what's left of the cost.
function refreshClaimBudget(touched) {
    if(!claimDialog || !claimDialog.budget) {
        return;
    }
    var budget = claimDialog.budget;
    if(touched === true || (this instanceof Element && this.id === "claim_quantity")) {
        budget.touched = true;
    }
    var total = claimBudgetTotal(budget);
    var rows = budget.rows;

    // Fill in the rows nobody chose an amount for. Someone the viewer can't
    // change who hasn't said what they pay keeps a share of what's left, so
    // a co-buyer typing the price isn't handed all of it. A gift one person
    // buys alone is left as it is: it counts as theirs in full without being
    // saved that way, so a second buyer joining doesn't find it taken.
    var auto = [];
    var unset = 0;
    var chosen = 0;
    for(var i = 0; i < rows.length; i++) {
        if(rows[i].editable && !rows[i].fixed) {
            auto.push(rows[i]);
        } else if(typeof rows[i].amount === "number") {
            chosen += rows[i].amount;
        } else if(!rows[i].editable) {
            unset++;
        }
    }
    if(budget.touched && rows.length > 1 && auto.length > 0) {
        var left = roundCents(total - chosen);
        if(total > 0 && left > 0) {
            fillClaimShares(auto, left, unset);
        } else {
            for(var k = 0; k < auto.length; k++) {
                auto[k].amount = null;
            }
        }
    }

    var alone = rows.length === 1 && rows[0].amount === null && total > 0;
    var active = document.activeElement;
    for(var r = 0; r < rows.length; r++) {
        var row = rows[r];
        if(row.editable) {
            var amountInput = document.getElementById("claim-share-amount-" + r);
            var percentInput = document.getElementById("claim-share-percent-" + r);
            if(amountInput && amountInput !== active && !row.fixed) {
                amountInput.value = row.amount !== null ? String(row.amount) : "";
            }
            if(amountInput) {
                amountInput.placeholder = alone ? String(roundCents(total)) : "";
            }
            if(percentInput) {
                percentInput.disabled = !(total > 0);
                percentInput.placeholder = alone ? "100" : "";
                if(percentInput !== active) {
                    percentInput.value = claimPercentText(row.amount, total);
                }
            }
        } else {
            var percentText = document.getElementById("claim-share-percent-text-" + r);
            if(percentText) {
                var percent = claimPercentText(row.amount, total);
                percentText.textContent = percent ? percent + " %" : "";
            }
        }
    }

    var hint = document.getElementById("claim-price-hint");
    if(hint) {
        hint.textContent = claimPriceHint(budget);
    }
    var priceInput = document.getElementById("claim_price");
    if(priceInput) {
        var wishTotal = claimWishTotal(budget);
        priceInput.placeholder = wishTotal > 0 ? String(roundCents(wishTotal)) : "";
    }

    var editable = 0;
    for(var e = 0; e < rows.length; e++) {
        editable += rows[e].editable ? 1 : 0;
    }
    var split = document.getElementById("claim-split");
    if(split) {
        split.hidden = !(total > 0) || editable < 2;
    }
    drawClaimCoverage(budget, total, alone);
}

// Spreads left evenly over rows and the unset people who get a share but
// aren't written to. With nobody unset, the last row takes what rounding
// leaves, so the rows add up to left exactly.
function fillClaimShares(rows, left, unset) {
    var each = Math.floor(left / (rows.length + unset) * 100) / 100;
    for(var i = 0; i < rows.length; i++) {
        rows[i].amount = i === rows.length - 1 && unset === 0 ? roundCents(left - each * (rows.length - 1)) : each;
    }
}

// The bar under "Who pays what": each person's share as a part of what the
// gift costs, so how it is split, and what's left, show at a glance. The
// sentence under it says the same in words.
function drawClaimCoverage(budget, total, alone) {
    var bar = document.getElementById("claim-coverage");
    var text = document.getElementById("claim-coverage-text");
    if(!bar || !text) {
        return;
    }
    var covered = 0;
    var shares = [];
    for(var i = 0; i < budget.rows.length; i++) {
        var amount = budget.rows[i].amount;
        if(alone) {
            amount = total;
        }
        if(typeof amount === "number" && amount > 0) {
            covered += amount;
            shares.push(amount);
        }
    }
    covered = roundCents(covered);

    if(total > 0) {
        var whole = Math.max(total, covered);
        var parts = "";
        for(var j = 0; j < shares.length; j++) {
            parts += `<span class="claim-coverage-part" style="width: ${(shares[j] / whole * 100).toFixed(3)}%"></span>`;
        }
        bar.innerHTML = parts;
        bar.hidden = false;
        if(covered > total) {
            text.textContent = t("{covered} of {total} covered, {over} more than it costs.", {covered: plainPrice(covered), total: plainPrice(total), over: plainPrice(roundCents(covered - total))});
        } else {
            text.textContent = t("{covered} of {total} covered.", {covered: plainPrice(covered), total: plainPrice(total)});
        }
    } else {
        bar.innerHTML = "";
        bar.hidden = true;
        if(budget.rows.length < 2) {
            text.textContent = "";
        } else if(covered > 0) {
            text.textContent = t("{covered} in all. Write what it costs to split it by percentage.", {covered: plainPrice(covered)});
        } else {
            text.textContent = t("Write what it costs to split it by percentage.");
        }
    }
}

// The user typed an amount for a row: it is theirs now, and the rest of the
// cost is spread over the rows nobody chose an amount for.
function changeClaimShareAmount(index) {
    var row = claimDialog && claimDialog.budget ? claimDialog.budget.rows[index] : null;
    if(!row) {
        return;
    }
    var text = this.value.trim();
    var amount = text === "" ? null : parseFloat(text);
    row.invalid = (text === "" && !this.validity.valid) || (amount !== null && (isNaN(amount) || amount < 0));
    row.amount = row.invalid ? null : (amount === null ? null : roundCents(amount));
    row.fixed = true;
    claimDialog.budget.touched = true;
    refreshClaimBudget();
}

// The user typed a percentage for a row: its amount follows from the cost.
function changeClaimSharePercent(index) {
    var budget = claimDialog ? claimDialog.budget : null;
    var row = budget ? budget.rows[index] : null;
    if(!row) {
        return;
    }
    var total = claimBudgetTotal(budget);
    var percent = parseFloat(this.value);
    if(this.value.trim() === "") {
        row.amount = null;
    } else if(!isNaN(percent) && percent >= 0 && total > 0) {
        row.amount = roundCents(total * percent / 100);
    } else {
        return;
    }
    row.invalid = false;
    row.fixed = true;
    budget.touched = true;
    var amountInput = document.getElementById("claim-share-amount-" + index);
    if(amountInput) {
        amountInput.value = row.amount !== null ? String(row.amount) : "";
    }
    refreshClaimBudget();
}

// Shares what's left of the cost, after the amounts the organizer can't
// change, evenly between everyone whose amount they can and anyone they
// can't change who hasn't said what they pay.
function splitClaimEvenly() {
    var budget = claimDialog ? claimDialog.budget : null;
    if(!budget) {
        return false;
    }
    var total = claimBudgetTotal(budget);
    var editable = [];
    var unset = 0;
    var others = 0;
    for(var i = 0; i < budget.rows.length; i++) {
        var row = budget.rows[i];
        if(row.editable) {
            editable.push(row);
        } else if(typeof row.amount === "number") {
            others += row.amount;
        } else {
            unset++;
        }
    }
    var left = Math.max(roundCents(total - others), 0);
    if(editable.length === 0) {
        return false;
    }
    fillClaimShares(editable, left, unset);
    for(var j = 0; j < editable.length; j++) {
        var target = editable[j];
        target.fixed = true;
        target.invalid = false;
        var input = document.getElementById("claim-share-amount-" + budget.rows.indexOf(target));
        if(input) {
            input.value = String(target.amount);
        }
    }
    budget.touched = true;
    refreshClaimBudget();
    return false;
}

// Fetches who the organizer may add, for the picker under "Who pays what".
function loadClaimCandidates(wishID) {
    var budget = claimDialog.budget;
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if(this.readyState != 4) {
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            console.log(e + ' - Response: ' + this.responseText);
            return;
        }
        if(result.error) {
            console.log("Failed to list who can be added: " + result.error);
            return;
        }
        // The dialog may have closed, or opened on another claim, since.
        if(!claimDialog || claimDialog.budget !== budget) {
            return;
        }
        budget.candidates = result.users ? result.users : [];
        budget.addingClosed = !!result.adding_closed;
        renderClaimAddOptions();
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishes/" + wishID + "/claim/candidates");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// The people the organizer may still add: those the server listed and
// those taken off in this dialog, less anyone on the claim now.
function claimAddChoices(budget) {
    var on = {};
    for(var i = 0; i < budget.rows.length; i++) {
        if(budget.rows[i].id) {
            on[budget.rows[i].id] = true;
        }
    }
    var choices = [];
    var people = budget.candidates.concat(budget.removed.map(function(row) { return row.user; }));
    for(var j = 0; j < people.length; j++) {
        if(!on[people[j].id]) {
            on[people[j].id] = true;
            choices.push(people[j]);
        }
    }
    choices.sort(function(a, b) {
        return claimPersonName(a).localeCompare(claimPersonName(b));
    });
    return choices;
}

function renderClaimAddOptions() {
    var budget = claimDialog ? claimDialog.budget : null;
    var box = document.getElementById("claim-add");
    var select = document.getElementById("claim_add_person");
    if(!budget || !box || !select) {
        return;
    }
    var closedHint = document.getElementById("claim-add-closed");
    if(closedHint) {
        closedHint.hidden = !budget.addingClosed;
    }
    if(budget.addingClosed) {
        box.hidden = true;
        return;
    }
    var choices = claimAddChoices(budget);
    var html = `<option value="">${t("Choose someone")}</option>`;
    for(var i = 0; i < choices.length; i++) {
        html += `<option value="${escapeHTML(choices[i].id)}">${escapeHTML(claimPersonName(choices[i]))}</option>`;
    }
    select.innerHTML = html;
    box.hidden = choices.length === 0;
}

// Redraws the rows after someone was added or taken off, keeping what was
// typed, which the rows hold.
function renderClaimShares() {
    var budget = claimDialog.budget;
    document.getElementById("claim-shares").innerHTML = claimShareRowsHTML(budget);
    for(var i = 0; i < budget.rows.length; i++) {
        var input = document.getElementById("claim-share-amount-" + i);
        if(input && budget.rows[i].fixed) {
            input.value = budget.rows[i].amount !== null ? String(budget.rows[i].amount) : "";
        }
    }
    renderClaimAddOptions();
    refreshClaimBudget();
}

// Puts the person chosen in the picker on the claim, as of the next save.
function addClaimPerson() {
    var budget = claimDialog ? claimDialog.budget : null;
    var select = document.getElementById("claim_add_person");
    if(!budget || !select || select.value === "") {
        if(select) {
            select.focus();
        }
        return false;
    }
    var id = select.value;
    var row = null;
    for(var i = 0; i < budget.removed.length; i++) {
        if(budget.removed[i].id === id) {
            row = budget.removed.splice(i, 1)[0];
            break;
        }
    }
    if(!row) {
        var choices = claimAddChoices(budget);
        for(var j = 0; j < choices.length; j++) {
            if(choices[j].id === id) {
                row = {id: id, user: choices[j], editable: true, removable: true, amount: null, original: null, fixed: false, invalid: false, added: true};
            }
        }
    }
    if(!row) {
        return false;
    }
    budget.rows.push(row);
    budget.touched = true;
    renderClaimShares();
    var input = document.getElementById("claim-share-amount-" + (budget.rows.length - 1));
    if(input) {
        input.focus();
    }
    return false;
}

// Takes a co-buyer off the claim, as of the next save.
function removeClaimPerson(index) {
    var budget = claimDialog ? claimDialog.budget : null;
    if(!budget || !budget.rows[index] || !budget.rows[index].removable) {
        return false;
    }
    var row = budget.rows.splice(index, 1)[0];
    if(!row.added) {
        budget.removed.push(row);
    }
    budget.touched = true;
    renderClaimShares();
    var select = document.getElementById("claim_add_person");
    var box = document.getElementById("claim-add");
    if(select && box && !box.hidden) {
        select.focus();
    } else {
        document.getElementById("claim_price").focus();
    }
    return false;
}

// Reads the price, the shares and the people added or taken off into body,
// as the API names them, leaving out what didn't change. It returns false,
// having shown why, when something can't be sent.
function readClaimBudget(body) {
    var budget = claimDialog.budget;
    if(!budget) {
        return true;
    }

    var priceInput = document.getElementById("claim_price");
    var priceText = priceInput.value.trim();
    var previous = claimDialog.previous.price;
    if(priceText === "") {
        if(!priceInput.validity.valid) {
            showClaimDialogError(t("Write what it costs as a number above zero, such as 499."));
            priceInput.focus();
            return false;
        } else if(previous !== null) {
            body.clear_price = true;
        }
    } else {
        var price = parseFloat(priceText);
        if(isNaN(price) || price <= 0) {
            showClaimDialogError(t("Write what it costs as a number above zero, such as 499."));
            priceInput.focus();
            return false;
        } else if(price !== previous) {
            body.price = price;
        }
    }

    var contributions = [];
    for(var i = 0; i < budget.rows.length; i++) {
        var row = budget.rows[i];
        if(!row.editable) {
            continue;
        } else if(row.invalid) {
            showClaimDialogError(t("Write each share as a number of zero or more, such as 250."));
            document.getElementById("claim-share-amount-" + i).focus();
            return false;
        } else if(row.amount !== row.original) {
            contributions.push({user_id: row.id, amount: row.amount});
        }
    }
    if(contributions.length > 0) {
        body.contributions = contributions;
    }

    var added = budget.rows.filter(function(row) { return row.added; }).map(function(row) { return row.id; });
    if(added.length > 0) {
        body.add_participants = added;
    }
    if(budget.removed.length > 0) {
        body.remove_participants = budget.removed.map(function(row) { return row.id; });
    }
    return true;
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

// Saves "Your claim": the claim's settings and its plan in one request, so
// either all of it is saved or none of it is.
function saveClaimDialog() {
    if(!claimDialog) {
        return false;
    }
    var body = {};
    if(!readClaimFields(body, claimDialog.previous) || !readClaimBudget(body)) {
        return false;
    }
    if(Object.keys(body).length === 0) {
        toggleModal(false);
        return false;
    }
    var dialog = claimDialog;
    return sendClaimDialog("PATCH", dialog.entry.wish.id, "/claim/plan", body, function(result) {
        toggleModal(false);
        success(translateAPIMessage(result.message));
        dialog.options.onSaved(result.claim);
    });
}

// Unclaims the wish (the organizer) or leaves the claim (anyone else on it),
// after asking.
function leaveClaimDialog() {
    if(!claimDialog) {
        return false;
    }
    var dialog = claimDialog;
    var organizer = ownClaimOf(dialog.entry).user.id === dialog.userID;
    var question = organizer ? t("Unclaim “{name}”?", {name: isolate(dialog.entry.wish.name)}) : t("Leave the claim on “{name}”?", {name: isolate(dialog.entry.wish.name)});
    if(!confirm(question)) {
        return false;
    }
    var body = {};
    if(dialog.options.wishlistID) {
        body.wishlist_id = dialog.options.wishlistID;
    }
    return sendClaimDialog("POST", dialog.entry.wish.id, "/claim/leave", body, function(result) {
        toggleModal(false);
        success(translateAPIMessage(result.message));
        dialog.options.onLeft(result);
    });
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    chooseClaimProgress,
    saveClaimDialog,
    leaveClaimDialog,
    refreshClaimBudget,
    changeClaimShareAmount,
    changeClaimSharePercent,
    splitClaimEvenly,
    addClaimPerson,
    removeClaimPerson
});

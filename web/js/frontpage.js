function load_page(result) {

    if(result !== false) {

        try {

            var login_data = JSON.parse(result);

            if(login_data.error === "You must verify your account.") {
                verifyRedirect();
                return;
            }

            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            admin = login_data.data.admin;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            admin = false;
        }

        showAdminMenu(admin)

    } else {
        var login_data = false;
        var email = ""
        var first_name = ""
        var last_name = ""
        admin = false;
    }

    var html = `
                ${modalMarkup()}

                <div class="" id="front-page">
                    
                    <div class="module">
                    
                        <div class="title">
                            {{.appName}}
                        </div>

                        <div class="text-body" id="main-text" style="text-align: center;">
                            {{if .appDescriptionIsDefault}}${t("Share wishlists in a meaningful way.")}{{else}}{{.appDescription}}{{end}}

                            <p class="front-welcome">${t("Make wishlists, share them with your groups, and plan the gifts you're buying for others.")}</p>

                            <nav class="front-shortcuts" aria-label="${t("Shortcuts")}">
                                <a class="front-row front-shortcut" href="/wishlists"><img class="icon-img" src="/assets/list.svg" alt="">${t("My wishlists")}</a>
                                <a class="front-row front-shortcut" href="/claims"><img class="icon-img" src="/assets/gift.svg" alt="">${t("My claims")}</a>
                                <a class="front-row front-shortcut" href="/groups"><img class="icon-img" src="/assets/users.svg" alt="">${t("Groups")}</a>
                            </nav>

                            <div class="front-lists">
                                <section class="front-list" id="wishlists-front-page" aria-labelledby="wishlists-title">
                                    <h2 id="wishlists-title" class="title-two front-list-title">${t("Recently updated wishlists")}</h2>
                                    <div id="wishlists-box" class="front-list-rows">
                                        <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                                            <img class="loading-icon" src="/assets/loading.svg" alt="">
                                        </div>
                                    </div>
                                </section>

                                <section class="front-list" id="unanswered-front-page" aria-labelledby="unanswered-title" hidden>
                                    <h2 id="unanswered-title" class="title-two front-list-title">${t("Need an answer")}</h2>
                                    <div id="unanswered-box" class="front-list-rows"></div>
                                </section>

                                <section class="front-list" id="claims-front-page" aria-labelledby="claims-title" hidden>
                                    <h2 id="claims-title" class="title-two front-list-title">${t("Gifts to buy")}</h2>
                                    <div id="claims-box" class="front-list-rows"></div>
                                    <p class="front-list-more" id="claims-more"></p>
                                </section>
                            </div>

                        </div>

                        <div id="log-in-button" style="margin-top: 2em; display: none; width: 10em;">
                            <button id="update-button" type="submit" href="#" data-on-click="navigateTo" data-click-args="[&quot;/login&quot;]">${t("Log in")}</button>
                        </div>

                    </div>

                    <hr id="module-split"></hr>

                    <div class="module">

                        <div id="news-title" class="title" style="display: none;">
                            ${t("News:")}
                        </div>

                        <div class="loading-icon-wrapper" id="loading-icon-wrapper-news">
                            <img class="loading-icon" src="/assets/loading.svg">
                        </div>

                        <div id="news-box" class="news">
                        </div>
                        
                    </div>

                    <div class="module" id="new-news" style="display: none;">
                        <button id="register-button" ${onClick('createNewsPost', admin)} type="" href="/">${t("Create news post")}</button>
                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Welcome to the frontpage!");
    clearResponse();

    if(result !== false) {

        showLoggedInMenu();
        get_news(admin);
        getWishlists();
        getGiftsToBuy();
        getUnansweredGifts();

        if(admin) {
            document.getElementById('new-news').style.display = "flex";
        }

    } else {
        showLoggedOutMenu();
        document.getElementById('main-text').innerHTML = t("You need to login.");
        document.getElementById('log-in-button').style.display = 'inline-block';

        try {
            document.getElementById("loading-icon-wrapper-news").style.display = "none"
        } catch(e) {
            console.log("Error: " + e)
        }

        try {
            document.getElementById("module-split").style.display = "none"
        } catch(e) {
            console.log("Error: " + e)
        }
    }
}

function get_news(admin){
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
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
                news = result.news;

                console.log(news);

                console.log("Placing intial news: ")
                placeNewsPosts(news, admin);

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/news");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeNewsPosts(news_array, admin) {
    try {
        document.getElementById("loading-icon-wrapper-news").style.display = "none"
    } catch(e) {
        console.log("Error: " + e)
    }

    if(news_array.length == 0) {
        return;
    } else {
        document.getElementById("news-title").style.display = "inline-block"
    }

    var html = ''

    for(var i = 0; i < news_array.length; i++) {
        html += buildNewsPostHTML(news_array[i], admin)
    }

    news_object = document.getElementById("news-box")
    news_object.innerHTML = html
}

function removeNewsPost(newsPostID) {
    document.getElementById(`newsPost-${newsPostID}`).remove()
}

function verifyRedirect() {
    window.location = '/verify'
}

function placeNewsPost(newsPostObject, adminStatus) {
    try {
        var now = new Date();
        var date = new Date(Date.parse(newsPostObject.expiry_date));
        if(date.getTime() < now.getTime()) {
            removeNewsPost(newsPostObject.id)
            return
        }
    } catch(error) {
        console.log("Error: " + error)
    }

    document.getElementById(`newsPost-${newsPostObject.id}`).outerHTML = buildNewsPostHTML(newsPostObject, adminStatus)
    reorderPostsByDate();
}

function buildNewsPostHTML(newsPostObject, adminStatus) {
    html = "";

    // parse date object
    var transparentHTML = "";
    try {
        var now = new Date();
        var date = new Date(Date.parse(newsPostObject.date));
        var date_string = date.toLocaleDateString(dateLocale());
        if(date.getTime() > now.getTime()) {
            transparentHTML = "transparent"
        }
    } catch {
        var date_string = t("Error")
    }

    html += `<div class="news-post ${transparentHTML}" id="newsPost-${newsPostObject.id}">`

    html += `<input type="hidden" id="newsPostDate-${newsPostObject.id}" value="${newsPostObject.date}"></input>`

    if(adminStatus) {
        html += `
            <div class="profile-icon top-right-button" style="padding-top: 0;">
                <img class="icon-img clickable" src="/assets/edit.svg" title="${t("Edit news post")}" ${onClick('editNewsPost', String(newsPostObject.id))}>
                <img class="icon-img clickable" src="/assets/trash-2.svg" title="${t("Delete news post")}" ${onClick('deleteNewsPost', String(newsPostObject.id))}>
            </div>
        `
    }
    
    html += '<div id="news-title" class="title">';
    html += userText(newsPostObject.title)
    html += '</div>';

    html += '<div id="news-body" class="text-body">';
    html += userText(newsPostObject.body)
    html += '</div>';

    html += '<div id="news-body" class="text-date">';
    html += date_string
    html += '</div>';

    html += '</div>'

    return html
}

function reorderPostsByDate() {
    var wrapperId = "news-box"

    // Get the wrapper element
    const wrapper = document.getElementById(wrapperId);
  
    if (!wrapper) {
      console.error('Wrapper element not found');
      return;
    }
  
    // Convert child elements into an array for sorting
    const posts = Array.from(wrapper.children);
  
    // Sort posts based on the date in the hidden input
    posts.sort((a, b) => {
      const dateA = new Date(a.querySelector('input[type="hidden"]').value);
      const dateB = new Date(b.querySelector('input[type="hidden"]').value);
  
      // Sort in descending order (latest date first)
      return dateB - dateA;
    });
  
    // Append sorted posts back to the wrapper
    posts.forEach(post => wrapper.appendChild(post));
}

function getWishlists(){
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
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
                wishlists = result.wishlists;

                if(wishlists.length > 0) {
                    placeWishlists(wishlists);
                } else {
                    document.getElementById('wishlists-front-page').hidden = true
                }
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists?top=5&expired=false");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeWishlists(wishlistArray) {
    wishlistsHTML = "";

    for(var i = 0; i < wishlistArray.length; i++) {
        var wishlistHTML = createWishlistHTML(wishlistArray[i])
        wishlistsHTML += wishlistHTML
    }

    document.getElementById('wishlists-box').innerHTML = wishlistsHTML
}

// How many of the gifts left to buy the front page shows.
var GIFTS_TO_BUY_SHOWN = 5;

// Fills the "Gifts to buy" list: the caller's claims on coming occasions that
// haven't been given yet, soonest first, as GET /claims orders them. The list
// stays hidden when there are none.
function getGiftsToBuy() {
    getClaimsFor("auth/claims", function(result) {
        placeGiftsToBuy(giftsToBuy(result.claims ? result.claims : []));
    });
    return false;
}

// Links to "My claims" when it asks whether the user gave some gifts, which
// they wouldn't know otherwise: not everything that ends a claim is e-mailed.
function getUnansweredGifts() {
    getClaimsFor("auth/claims/given", function(result) {
        var count = result.unanswered ? result.unanswered.length : 0;
        if(count == 0) {
            return;
        }
        document.getElementById("unanswered-box").innerHTML = frontRowHTML(
            "/claims",
            "/assets/gift.svg",
            tPlural(count, "{count} gift", "{count} gifts"),
            tPlural(count, "Did you give it? Only you know.", "Did you give them? Only you know."),
            ""
        );
        document.getElementById("unanswered-front-page").hidden = false;
    });
    return false;
}

function getClaimsFor(path, onDone) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                return;
            }
            if(!result.error) {
                onDone(result);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// The claims still to buy or give: on a wishlist whose date hasn't passed,
// not yet given. Each is {claim, wish}, the claim being the caller's own,
// which the API filled the plan in on.
function giftsToBuy(entries) {
    var now = new Date();
    var gifts = [];
    for(var i = 0; i < entries.length; i++) {
        var wishlist = entries[i].wishlist;
        if(wishlist.expires && wishlist.date && new Date(Date.parse(wishlist.date)) < now) {
            continue;
        }
        var claims = entries[i].wish.wishclaim ? entries[i].wish.wishclaim : [];
        for(var j = 0; j < claims.length; j++) {
            if(claims[j].plan && claims[j].plan.progress !== "given") {
                gifts.push({claim: claims[j], wish: entries[i].wish});
            }
        }
    }
    return gifts;
}

function placeGiftsToBuy(gifts) {
    if(gifts.length == 0) {
        return;
    }
    var html = "";
    for(var i = 0; i < gifts.length && i < GIFTS_TO_BUY_SHOWN; i++) {
        html += giftToBuyHTML(gifts[i]);
    }
    document.getElementById('claims-box').innerHTML = html;

    var more = gifts.length - GIFTS_TO_BUY_SHOWN;
    document.getElementById('claims-more').innerHTML = more > 0 ? `<a href="/claims">${escapeHTML(tPlural(more, "{count} more on My claims", "{count} more on My claims"))}</a>` : "";
    document.getElementById('claims-front-page').hidden = false;
}

function giftToBuyHTML(gift) {
    var owner = gift.wish.owner_id;
    var bought = gift.claim.plan.progress === "bought";
    return frontRowHTML(
        "/claims#claim-" + encodeURIComponent(gift.claim.id),
        "/assets/gift.svg",
        gift.wish.name,
        t("For {names}", {names: isolate(owner.first_name + " " + owner.last_name)}),
        `<span class="claim-progress claim-progress-${bought ? "bought" : "planned"}">${bought ? t("Bought") : t("Planned")}</span>`
    );
}

// One row of the front page's lists: an icon, the name, a line saying whose
// it is or who it's for, and one fact pill. Every argument but pillHTML is
// plain text.
function frontRowHTML(href, icon, name, detail, pillHTML) {
    return `
        <a class="front-row" href="${escapeHTML(href)}">
            <img class="icon-img" src="${icon}" alt="">
            <span class="front-row-text">
                <span class="front-row-name">${userText(name)}</span>
                <span class="front-row-detail">${escapeHTML(detail)}</span>
            </span>
            ${pillHTML}
        </a>
    `;
}

function createWishlistHTML(wishlistObject) {
    var owner = wishlistObject.owner;
    var date = "";
    if(wishlistObject.expires && wishlistObject.date) {
        date = `<span class="wish-price" title="${t("Date")}">${escapeHTML(GetDateString(new Date(Date.parse(wishlistObject.date))))}</span>`;
    }
    return frontRowHTML("/wishlists/" + encodeURIComponent(wishlistObject.id), "/assets/list.svg", wishlistObject.name, owner.first_name + " " + owner.last_name, date);
}

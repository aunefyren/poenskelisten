var api_url = window.location.origin + "/api/";

// Load service worker
if('serviceWorker' in navigator) {
    navigator.serviceWorker.register('/service-worker.js')
.then((reg) => {
    // registration worked
    console.log('Registration succeeded. Scope is ' + reg.scope);
})};

// Make XHTTP requests
function makeRequest (method, url, data) {
    return new Promise(function (resolve, reject) {
    var xhr = new XMLHttpRequest();
    xhr.open(method, url);
    xhr.onload = function () {
      if (this.status >= 200 && this.status < 300) {
        resolve(xhr.response);
      } else {
        reject({
          status: this.status,
          statusText: xhr.statusText
        });
      }
    };
    xhr.onerror = function () {
      reject({
        status: this.status,
        statusText: xhr.statusText
      });
    };
    if(method=="POST" && data){
        xhr.send(data);
    }else{
        xhr.send();
    }
    });
}

// Set new browser cookie
function set_cookie(cname, cvalue, exdays) {
    cvalue = encodeURI(cvalue)
    var d = new Date();
    d.setTime(d.getTime() + (exdays*24*60*60*1000));
    var expires = "expires="+ d.toUTCString();
    document.cookie = cname + '=' + cvalue + "; " + expires + "; path=/; samesite=strict;";
}

// The API access token is kept only in this page's memory (the jwt global) and
// re-minted from the HttpOnly refresh cookie on each page load. It used to be
// stored in a JS-readable "poenskelisten" cookie, which let any injected script
// read a token that stayed on disk for days; expire that cookie wherever an old
// browser still holds one.
var LEGACY_ACCESS_TOKEN_COOKIE = "poenskelisten";

function clearAccessToken() {
    jwt = "";
    set_cookie(LEGACY_ACCESS_TOKEN_COOKIE, "", -1);
}

set_cookie(LEGACY_ACCESS_TOKEN_COOKIE, "", -1);

// OAuth 2.1 first-party client config. The web app is a public PKCE client of
// Pønskelisten's own authorization server.
var OAUTH_CLIENT_ID = "poenskelisten-web";

// Server-rendered from config (main.go templateData). LOCAL_LOGIN_ENABLED is
// false on an OIDC-only instance, where password login, registration and reset
// are refused by the API.
var LOCAL_LOGIN_ENABLED = {{.localLoginEnabled}};
var OIDC_PROVIDER_NAME = {{.oidcProviderNameJSON}};
// Absolute and on external_url even when this page was opened on one of the
// additional URLs: the IdP only ever returns to external_url, and the flow's
// state cookie has to be set on that same origin.
var OIDC_LOGIN_URL = {{.oidcLoginURLJSON}};
var oauth_base = window.location.origin + "/oauth/";
var sessionRefreshTimer = null;
var sessionRefreshActive = false;
// Seconds, from the last token response's expires_in; the server's lifetime is
// configurable (access_token_minutes), so this is only the initial guess.
var accessTokenLifetime = 15 * 60;

// base64url without padding (for PKCE + state).
function base64UrlEncode(bytes) {
    var str = btoa(String.fromCharCode.apply(null, bytes));
    return str.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function randomString(length) {
    var arr = new Uint8Array(length);
    crypto.getRandomValues(arr);
    return base64UrlEncode(arr).slice(0, length);
}

// Generate a PKCE verifier + S256 challenge.
function generatePKCE() {
    var verifier = randomString(64);
    return sha256(new TextEncoder().encode(verifier)).then(function(digest) {
        return { verifier: verifier, challenge: base64UrlEncode(digest) };
    });
}

// SHA-256 of a byte array, resolving to a Uint8Array. crypto.subtle only exists
// in secure contexts (HTTPS or localhost), so a plain-HTTP install reached by IP
// or hostname falls back to a pure-JS implementation — without it, login can't
// even start there.
function sha256(bytes) {
    if (window.crypto && window.crypto.subtle) {
        return window.crypto.subtle.digest("SHA-256", bytes).then(function(digest) {
            return new Uint8Array(digest);
        });
    }
    return Promise.resolve(sha256Fallback(bytes));
}

// Straight FIPS 180-4 SHA-256; only used when crypto.subtle is unavailable.
function sha256Fallback(bytes) {
    var K = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
        0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
        0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
        0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
        0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
        0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
        0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2
    ];
    var H = new Uint32Array([
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19
    ]);
    var rotr = function(x, n) { return (x >>> n) | (x << (32 - n)); };

    // Pad: 0x80, zeros, then the 64-bit big-endian bit length, to a multiple of 64 bytes.
    var length = bytes.length;
    var padded = new Uint8Array(((length + 72) >> 6) << 6);
    padded.set(bytes);
    padded[length] = 0x80;
    var view = new DataView(padded.buffer);
    view.setUint32(padded.length - 8, Math.floor(length / 0x20000000));
    view.setUint32(padded.length - 4, (length << 3) >>> 0);

    var W = new Uint32Array(64);
    for (var offset = 0; offset < padded.length; offset += 64) {
        for (var t = 0; t < 16; t++) {
            W[t] = view.getUint32(offset + t * 4);
        }
        for (t = 16; t < 64; t++) {
            var s0 = rotr(W[t - 15], 7) ^ rotr(W[t - 15], 18) ^ (W[t - 15] >>> 3);
            var s1 = rotr(W[t - 2], 17) ^ rotr(W[t - 2], 19) ^ (W[t - 2] >>> 10);
            W[t] = (W[t - 16] + s0 + W[t - 7] + s1) | 0;
        }

        var a = H[0], b = H[1], c = H[2], d = H[3], e = H[4], f = H[5], g = H[6], h = H[7];
        for (t = 0; t < 64; t++) {
            var t1 = (h + (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) + ((e & f) ^ (~e & g)) + K[t] + W[t]) | 0;
            var t2 = ((rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0;
            h = g; g = f; f = e; e = (d + t1) | 0;
            d = c; c = b; b = a; a = (t1 + t2) | 0;
        }
        H[0] += a; H[1] += b; H[2] += c; H[3] += d; H[4] += e; H[5] += f; H[6] += g; H[7] += h;
    }

    var out = new Uint8Array(32);
    var outView = new DataView(out.buffer);
    for (var i = 0; i < 8; i++) {
        outView.setUint32(i * 4, H[i]);
    }
    return out;
}

// Pages where an unauthenticated visit should NOT auto-start the OAuth flow
// (they render on their own, or are part of the flow itself).
function isPublicAuthPage() {
    var p = window.location.pathname;
    return p === "/login" || p === "/login/mfa" || p === "/register" || p === "/verify" || p === "/enroll" ||
        p === "/oauth/callback" || p.indexOf("/wishlists/public") === 0;
}

// Begin the authorization-code + PKCE flow: stash verifier/state and where to
// return, then redirect to /oauth/authorize.
function startAuthorizeFlow() {
    generatePKCE().then(function(pkce) {
        var state = randomString(32);
        sessionStorage.setItem("pkce_verifier", pkce.verifier);
        sessionStorage.setItem("oauth_state", state);
        sessionStorage.setItem("post_login_redirect", window.location.pathname + window.location.search);

        var params = new URLSearchParams({
            client_id: OAUTH_CLIENT_ID,
            response_type: "code",
            redirect_uri: window.location.origin + "/oauth/callback",
            scope: "openid profile email",
            state: state,
            code_challenge: pkce.challenge,
            code_challenge_method: "S256"
        });
        window.location.href = oauth_base + "authorize?" + params.toString();
    }).catch(function(e) {
        console.log("Failed to start authorization flow: " + e);
        if(window.location.pathname !== "/login") {
            window.location.href = "/login";
        }
    });
}

// Handle the /oauth/callback: exchange the code for tokens, then return the user
// to where they started.
function handleOAuthCallback() {
    var params = new URLSearchParams(window.location.search);
    var code = params.get("code");
    var state = params.get("state");
    var oauthError = params.get("error");

    if(oauthError) {
        window.location.href = "/login?error=" + encodeURIComponent(oauthError);
        return;
    }
    if(!code || !state || state !== sessionStorage.getItem("oauth_state")) {
        window.location.href = "/login";
        return;
    }

    var body = new URLSearchParams({
        grant_type: "authorization_code",
        code: code,
        redirect_uri: window.location.origin + "/oauth/callback",
        client_id: OAUTH_CLIENT_ID,
        code_verifier: sessionStorage.getItem("pkce_verifier") || ""
    });

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            if(this.status >= 200 && this.status < 300) {
                try { result = JSON.parse(this.responseText); } catch(e) { result = null; }
            }
            // The token response also set the HttpOnly refresh cookie; the
            // destination page mints its own access token from it on load.
            if(result && result.access_token) {
                var dest = sessionStorage.getItem("post_login_redirect") || "/";
                sessionStorage.removeItem("pkce_verifier");
                sessionStorage.removeItem("oauth_state");
                sessionStorage.removeItem("post_login_redirect");
                if(dest === "/oauth/callback" || dest.indexOf("/login") === 0) {
                    dest = "/";
                }
                window.location.href = dest;
                return;
            }
            window.location.href = "/login";
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", oauth_base + "token");
    xhttp.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhttp.send(body.toString());
}

// Roll the access token using the refresh cookie via the OAuth token endpoint.
// onFailure gets the HTTP status (0 when the request never got an answer).
function refreshAccessToken(onSuccess, onFailure) {
    var body = new URLSearchParams({ grant_type: "refresh_token", client_id: OAUTH_CLIENT_ID });

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            if(this.status >= 200 && this.status < 300) {
                var result;
                try { result = JSON.parse(this.responseText); } catch(e) { result = null; }
                if(result && result.access_token) {
                    jwt = result.access_token;
                    if(result.expires_in > 0) {
                        accessTokenLifetime = result.expires_in;
                    }
                    if(sessionRefreshActive) {
                        scheduleSessionRefresh();
                    }
                    if(onSuccess) onSuccess();
                    return;
                }
            }
            if(onFailure) onFailure(this.status);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", oauth_base + "token");
    xhttp.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhttp.send(body.toString());
}

// Access tokens are short-lived, so roll them on a timer while a tab is open to
// keep an active session alive between reloads.
function startSessionRefreshTimer() {
    if(isPublicAuthPage()) {
        return;
    }
    if(sessionRefreshActive) {
        return;
    }
    sessionRefreshActive = true;
    scheduleSessionRefresh();
}

// Refresh at two thirds of the access token's lifetime, leaving room for a slow
// request before it expires. A successful refresh schedules the next one; a
// failed one (e.g. a network blip) is retried after the same delay.
function scheduleSessionRefresh() {
    if(sessionRefreshTimer !== null) {
        clearTimeout(sessionRefreshTimer);
    }
    var delaySeconds = Math.max(30, Math.floor(accessTokenLifetime * 2 / 3));
    sessionRefreshTimer = setTimeout(function() {
        sessionRefreshTimer = null;
        refreshAccessToken(null, onScheduledRefreshFailed);
    }, delaySeconds * 1000);
}

// A refresh the token endpoint refused (400 invalid_grant, 401) won't succeed
// on a retry: the session was revoked, by a password change or reset or by
// "sign out everywhere". Retrying would only leave the tab running on its
// current access token until that expires and every request fails. Start the
// authorization flow instead: a browser still signed in (the one the password
// was changed in) comes straight back to this page with new tokens, and one
// that was signed out ends up at the login page. Anything else (no answer,
// rate limiting, a server error) is retried later.
function onScheduledRefreshFailed(status) {
    if(status === 400 || status === 401) {
        sessionRefreshActive = false;
        startAuthorizeFlow();
        return;
    }
    scheduleSessionRefresh();
}

// Bootstrap the page: ensure a valid access token (refresh, or start the OAuth
// flow), then load the current user. triedRefresh guards against a refresh loop.
// A fresh page has no token in memory, so it always starts with a refresh; on
// the public/auth pages a failed refresh just means "logged out".
function get_login(cookie, triedRefresh) {
    triedRefresh = triedRefresh === true;
    jwt = cookie ? cookie : "";

    // status is that of the request that failed, 0 when it got no answer.
    var giveUp = function(status) {
        if(isPublicAuthPage()) {
            load_page(false);
        } else if(status === 0) {
            // Signing in needs the server too. Offline, the service worker
            // answers that navigation with a page that ends up back here, so
            // going there would reload the tab over and over.
            error(t("Could not reach the server. Check your connection and reload the page."));
        } else {
            startAuthorizeFlow();
        }
    };

    var recover = function(status) {
        // The callback page is mid-exchange; refreshing there would race it.
        if(!triedRefresh && window.location.pathname !== "/oauth/callback") {
            refreshAccessToken(function() { get_login(jwt, true); }, giveUp);
        } else {
            giveUp(status);
        }
    };

    if(jwt === "") {
        recover();
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            if(this.status >= 200 && this.status < 300) {
                // A language saved in the user's account applies on every
                // device; this reloads the page in it when the browser's
                // cookie says otherwise.
                if(applyUserLanguage(userLanguageFrom(this.responseText))) {
                    return;
                }
                load_page(this.responseText);
                startSessionRefreshTimer();
                return;
            }
            // Token missing/expired/invalid — try to recover.
            clearAccessToken();
            recover(this.status);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/me");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

// The language saved in the signed-in user's account, from the /auth/me
// answer; empty when they follow the server's default.
function userLanguageFrom(responseText) {
    try {
        var data = JSON.parse(responseText).data;
        return data && typeof data.language === "string" ? data.language : "";
    } catch(e) {
        return "";
    }
}

// The options of a language picker: every available language under its own
// name, with the one tagged selected chosen. defaultLabel, when given, adds a
// first option, value "", for following the server's default.
function languageOptionsHTML(selected, defaultLabel) {
    var html = "";
    if(defaultLabel) {
        html += '<option value=""' + (selected === "" ? ' selected' : '') + '>' + escapeHTML(defaultLabel) + '</option>';
    }
    for(var i = 0; i < I18N_LANGUAGES.length; i++) {
        var language = I18N_LANGUAGES[i];
        html += '<option value="' + escapeHTML(language.tag) + '" lang="' + escapeHTML(language.tag) + '"' +
            (language.tag === selected ? ' selected' : '') + '>' + escapeHTML(language.name) + '</option>';
    }
    return html;
}

// The language picker of the pages shown before signing in. It switches
// this browser only; signed-in users save theirs on the account page.
function languagePickerHTML() {
    return '<div class="language-picker">' +
        '<label for="language-picker">' + t("Language") + '</label>' +
        '<select id="language-picker" ' + onChange("pickLanguage") + '>' + languageOptionsHTML(I18N_LANGUAGE) + '</select>' +
        '</div>';
}

function pickLanguage() {
    switchLanguage(this.value);
}

// Called when login session was rejected, showing no content and an error
function invalid_session() {
    showLoggedOutMenu();
    document.getElementById('content').innerHTML = '';
    document.getElementById('card-header').innerHTML = t("Log in...");
    error(t("No access."));
}

// Call given URL, get image from API, call place_image() which is a local function, not here
function get_image(url, cookie, info, iteration) {

    if(iteration > 5) {
        return;
    } if (iteration =! null) {
        iteration++;
    }

    var json_jwt = JSON.stringify({});
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4 && this.status == 200) {
            var result;
            if(result = JSON.parse(this.responseText)) { 
                place_image(result.image, info);
            } else {
                place_image(false);
            }
        } else if(this.readyState == 4 && this.status == 404) {
            console.log('Image returned 404. Info: ' . info);

            setTimeout(() => {
                get_image(url, cookie, info, iteration);
            }, 5000);

        } else if(this.readyState == 4 && this.status !== 200 && this.status !== 404) {
            place_image(false);
        }
    };
    xhttp.withCredentials = false;
    xhttp.open("post", url);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", "Bearer " + cookie);
    xhttp.send(json_jwt);
    return;
}

/// Recieves file and returns Base64 string of file
function get_base64(file, onLoadCallback) {
    return new Promise(function(resolve, reject) {
        var reader = new FileReader();
        reader.onload = function() { resolve(reader.result); };
        reader.onerror = reject;
        reader.readAsDataURL(file);
    });
  }

// Show options that can be access when logged in
function showLoggedInMenu() {
    document.getElementById('login').classList.add('disabled');
    document.getElementById('login').classList.remove('enabled');

    document.getElementById('logout').classList.add('enabled');
    document.getElementById('logout').classList.remove('disabled');

    document.getElementById('groups').classList.add('enabled');
    document.getElementById('groups').classList.remove('disabled');

    document.getElementById('wishlists').classList.add('enabled');
    document.getElementById('wishlists').classList.remove('disabled');

    document.getElementById('claims').classList.add('enabled');
    document.getElementById('claims').classList.remove('disabled');

    document.getElementById('account').classList.add('enabled');
    document.getElementById('account').classList.remove('disabled');

    document.getElementById('register').classList.add('disabled');
    document.getElementById('register').classList.remove('enabled');
}

// Remove options not accessable when not logged in
function showLoggedOutMenu() {
    showAdminMenu(false);

    document.getElementById('login').classList.add('enabled');
    document.getElementById('login').classList.remove('disabled');

    document.getElementById('logout').classList.add('disabled');
    document.getElementById('logout').classList.remove('enabled');

    document.getElementById('groups').classList.add('disabled');
    document.getElementById('groups').classList.remove('enabled');

    document.getElementById('wishlists').classList.add('disabled');
    document.getElementById('wishlists').classList.remove('enabled');

    document.getElementById('claims').classList.add('disabled');
    document.getElementById('claims').classList.remove('enabled');

    document.getElementById('account').classList.add('disabled');
    document.getElementById('account').classList.remove('enabled');

    // No self-registration on an OIDC-only instance.
    if(LOCAL_LOGIN_ENABLED) {
        document.getElementById('register').classList.add('enabled');
        document.getElementById('register').classList.remove('disabled');
    } else {
        document.getElementById('register').classList.add('disabled');
        document.getElementById('register').classList.remove('enabled');
    }
}

// Escape untrusted strings before injecting them via innerHTML.
function escapeHTML(value) {
    return String(value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
}

// Text a user wrote, escaped, as HTML for an element of its own. <bdi> lays it
// out in its own direction, so an English name keeps its punctuation in place
// on an Arabic page, and the other way round. Not for attributes, <option> or
// <textarea>, which can't hold markup; inside a sentence, use isolate().
function userText(value) {
    return "<bdi>" + escapeHTML(value) + "</bdi>";
}

// A wish's price as HTML, with the admin's currency on the side and with the
// spacing they chose (the page's currency, currency_padding and
// currency_left, from the API), or "" for a wish without a price: none, or 0.
function formatPrice(price) {
    if(typeof price !== "number" || isNaN(price) || price === 0) {
        return "";
    }
    var symbol = escapeHTML(typeof currency === "string" ? currency : "");
    var space = (typeof currency_padding === "undefined" || currency_padding) ? " " : "";
    var amount = escapeHTML(formatNumber(price));
    if(typeof currency_left !== "undefined" && currency_left) {
        return isolateLTR(symbol + space + amount);
    }
    return isolateLTR(amount + space + symbol);
}

// Open a user-supplied link in a new tab, but only if it is an absolute http(s)
// URL. Wish links are attacker-controlled, so a javascript:/data: URL (e.g. one
// stored before the API restricted schemes) must never reach window.open.
// Callers pass the URL via a data- attribute rather than splicing it into an
// inline handler's JS string, where a quote in the URL would break out of it.
function openExternalURL(url) {
    var parsed;
    try {
        parsed = new URL(String(url));
    } catch(e) {
        error(t("Invalid link."));
        return false;
    }

    if(parsed.protocol !== "http:" && parsed.protocol !== "https:") {
        error(t("Invalid link."));
        return false;
    }

    window.open(parsed.href, '_blank', 'noopener,noreferrer');
    return true;
}

function showAdminMenu(admin) {
    if(admin) {
        document.getElementById('admin').classList.add('enabled');
        document.getElementById('admin').classList.remove('disabled');
    } else {
        document.getElementById('admin').classList.add('disabled');
        document.getElementById('admin').classList.remove('enabled');
    }
}

// Toggle navar expansion
function toggle_navbar() {
    var x = document.getElementById("navbar");
    var y = document.getElementById("nav-logo");
    if (!x.classList.contains("responsive")) {
        x.classList.add("responsive");
        x.classList.add("responsive");
        x.classList.remove("unresponsive");
        x.classList.remove("unresponsive");
        freezerScrolling(true);
    } else {
        x.classList.add("unresponsive");
        x.classList.add("unresponsive");
        x.classList.remove("responsive");
        x.classList.remove("responsive");
        freezerScrolling(false);
    }
}

// Toggle navbar if clicked outside
document.addEventListener('click', function(event) {
    var myModal = document.getElementById("myModal")
    if(myModal && myModal.classList.contains("open") && (event.target.id == "myModal" || event.target.id == "caption")) {
        toggleModal();
        return;
    }

    // Some pages (OAuth callback, enrollment gate) have no navbar; guard against it.
    var navbar = document.getElementById('navbar');
    if (!navbar) {
        return;
    }
    var isClickInsideElement = ignoreNav && ignoreNav.contains(event.target);
    if (!isClickInsideElement) {
        if (navbar.classList.contains('responsive')) {
            toggle_navbar();
        }
        return;
    }
});

// Function for checking file extension of file
function return_file_extension(filename) {
    return (/[.]/.exec(filename)) ? /[^.]+$/.exec(filename) : undefined;
}

// Removes notification from response bar
function clearResponse(){
    document.getElementById("response").innerHTML = '';
}

// Displays a blue notification
function info(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-info'>" + message + "</div>";
    window.scrollTo(0, 0);
}

// Displays a green notification
function success(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-success'>" + message + "</div>";
    window.scrollTo(0, 0);
    toggleModal(false);
}

// Displays a red notification
function error(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-danger'>" + message + "</div>";
    window.scrollTo(0, 0);
    toggleModal(false);
}

// When log out button is pressed, revoke the refresh session + SSO cookie (best
// effort), clear the local access token, and return to the login page.
function logout() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            clearAccessToken();
            window.location.href = '/login';
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", oauth_base + "revoke");
    xhttp.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhttp.send();
}

// Return GET parameters in a given URL
function get_url_parameters(url) {
    
    const parameters = {}
    try {
        let paramString = url.split('?')[1];
        let params_arr = paramString.split('&');
        for(let i = 0; i < params_arr.length; i++) {
            let pair = params_arr[i].split('=');
            parameters[pair[0]] = pair[1];
        }
    }
    catch {
        return false
    }

    return parameters;
}

// convert a Unicode string to a string in which
// each 16-bit unit occupies only one byte
function toBinary(string) {
    const codeUnits = Uint16Array.from(
        { length: string.length },
        (element, index) => string.charCodeAt(index)
    );
    const charCodes = new Uint8Array(codeUnits.buffer);

    let result = "";
    charCodes.forEach((char) => {
        result += String.fromCharCode(char);
    });
    return result;
}

function fromBinary(binary) {
    const bytes = Uint8Array.from({ length: binary.length }, (element, index) =>
        binary.charCodeAt(index)
    );
    const charCodes = new Uint16Array(bytes.buffer);

    let result = "";
    charCodes.forEach((char) => {
        result += String.fromCharCode(char);
    });
    return result;
}

function toBASE64(string) {
    var binaryString = toBinary(string);
    var base64String = btoa(binaryString);
    return base64String;
}

function fromBASE64(base64String) {
    var binaryString = atob(base64String);
    var string = fromBinary(binaryString);
    return string;
}

// A date with its month spelled out, the weekday too when giveWeekday is
// set. English pages keep the format the app has always used ("Sunday, 05.
// January, 2025"); other languages follow their own conventions.
function GetDateString(dateTime, giveWeekday) {
    if(I18N_LANGUAGE === "en") {
        return englishDateString(dateTime, giveWeekday);
    }
    var options = {day: "2-digit", month: "long", year: "numeric"};
    if(giveWeekday) {
        options.weekday = "long";
    }
    return formatDate(dateTime, options);
}

function englishDateString(dateTime, giveWeekday) {
    try {

        var weekDayArray = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"]
        var monthArray = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"]
        var weekDay = "";
        var month = "";
        var day = "";
        var year = "";

        var weekDayInt = dateTime.getDay();
        var monthInt = dateTime.getMonth();
        var dayInt = dateTime.getDate();
        var yearInt = dateTime.getYear();

        weekDay = weekDayArray[weekDayInt]
        month = monthArray[monthInt]
        day = padNumber(dayInt, 2)

        if(yearInt >= 100) {
            year = yearInt + 1900
        } else {
            year = 1900 + yearInt
        }

        if(giveWeekday) {
            return weekDay + ", " + day + ". " + month + ", " + year;
        } else {
            return day + ". " + month + ", " + year;
        }

    } catch(e) {
        console.log("Failed to generate string for date time. Error: " + e)
        return "Error"
    }
}

function padNumber(num, size) {
    var s = "000000000" + num;
    return s.substr(s.length-size);
}

// Opens the modal with modalHTML, replaces its content when it is already
// open, or closes it when called without HTML. While it is open, the page
// behind it is inert, so Tab can't reach it, and focus starts on the
// dialog's first field. Closing it returns focus to whatever opened it.
var modalOpener = null;
var modalInertElements = [];

// The page's one dialog, which toggleModal fills and opens. The × sits in
// the dialog's own corner, inside the frame around its content.
function modalMarkup() {
    return `
        <div id="myModal" class="modal modal-dialog closed">
            <div class="modal-frame">
                <button type="button" class="close" title="${t("Close")}" aria-label="${t("Close")}" data-on-click="toggleModal"><img class="icon-img" src="/assets/x.svg" alt=""></button>
                <div class="modalContent" id="modalContent"></div>
            </div>
            <div id="caption"></div>
        </div>
    `;
}

// The back arrow of a dialog with several steps, in its top-left corner
// opposite the ×: put it first in the dialog's content. action and args are
// the step to go back to, as for onClick.
function modalBackButton(action, ...args) {
    return `<button type="button" class="modal-back" ${onClick(action, ...args)} title="${t("Go back")}" aria-label="${t("Go back")}"><img class="icon-img" src="/assets/arrow-left.svg" alt=""></button>`;
}

function toggleModal(modalHTML) {
    var x = document.getElementById("myModal");
    if(x) {
        if (x.classList.contains("closed") && modalHTML) {
            modalOpener = document.activeElement;
            x.classList.add("open");
            x.classList.remove("closed");
            x.style.display = "block";
            freezerScrolling(true);
            setModalBackgroundInert(x, true);
        } else if(!modalHTML){
            var wasOpen = x.classList.contains("open");
            x.classList.add("closed");
            x.classList.remove("open");
            x.style.display = "none";
            freezerScrolling(false);
            setModalBackgroundInert(x, false);
            if(wasOpen) {
                restoreModalOpenerFocus();
            }
        }
        
        if(modalHTML) {
            document.getElementById("modalContent").innerHTML = modalHTML
            focusModalStart();
        }
    } else {
        freezerScrolling(false);
    }
}

// Makes everything outside the modal inert, or undoes it: each sibling of
// the modal and of every element it sits in, up to <body>.
function setModalBackgroundInert(modal, inert) {
    if(!inert) {
        modalInertElements.forEach(function(element) {
            element.inert = false;
        });
        modalInertElements = [];
        return;
    }
    for(var element = modal; element && element !== document.body; element = element.parentElement) {
        var parent = element.parentElement;
        if(!parent) {
            break;
        }
        Array.prototype.forEach.call(parent.children, function(sibling) {
            if(sibling !== element && !sibling.inert && sibling.tagName !== "SCRIPT") {
                sibling.inert = true;
                modalInertElements.push(sibling);
            }
        });
    }
}

// The modal's focusable controls, in Tab order.
function modalFocusables() {
    var modal = document.getElementById("myModal");
    if(!modal) {
        return [];
    }
    var selector = 'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])';
    return Array.prototype.filter.call(modal.querySelectorAll(selector), function(element) {
        return !element.disabled && element.type !== "hidden" && element.getClientRects().length > 0;
    });
}

// Moves focus to the modal's first field, or else its title, or else the
// content itself, so the next Tab starts inside the dialog.
function focusModalStart() {
    var content = document.getElementById("modalContent");
    if(!content) {
        return;
    }
    var field = Array.prototype.find.call(content.querySelectorAll("input, select, textarea"), function(element) {
        return !element.disabled && element.type !== "hidden" && element.getClientRects().length > 0;
    });
    var target = field || content.querySelector(".title, .title-two") || content;
    if(!field && !target.hasAttribute("tabindex")) {
        target.setAttribute("tabindex", "-1");
    }
    target.focus({ preventScroll: true });
}

function restoreModalOpenerFocus() {
    var opener = modalOpener;
    modalOpener = null;
    if(opener && opener !== document.body && document.contains(opener) && typeof opener.focus === "function") {
        opener.focus({ preventScroll: true });
    }
}

// Escape closes the open modal, like Cancel, and Tab and Shift+Tab wrap
// around inside it.
document.addEventListener("keydown", function(event) {
    var modal = document.getElementById("myModal");
    if(!modal || !modal.classList.contains("open")) {
        return;
    }
    if(event.key === "Escape") {
        event.preventDefault();
        toggleModal();
        return;
    }
    if(event.key !== "Tab") {
        return;
    }
    var focusables = modalFocusables();
    if(focusables.length === 0) {
        event.preventDefault();
        return;
    }
    var first = focusables[0];
    var last = focusables[focusables.length - 1];
    var inside = modal.contains(document.activeElement);
    if(event.shiftKey && (document.activeElement === first || !inside)) {
        event.preventDefault();
        last.focus();
    } else if(!event.shiftKey && (document.activeElement === last || !inside)) {
        event.preventDefault();
        first.focus();
    }
});

// Shows a form's error in its .form-error box (errorID), inside the form,
// which stays open, and enables the form's submit button again. Without
// the box, as on a step that has none, it shows error() instead and
// enables the open modal's submit button.
function showFormError(errorID, message) {
    var errorBox = document.getElementById(errorID);
    var form = errorBox ? errorBox.closest("form") : document.querySelector("#modalContent form");
    var submit = form ? form.querySelector('button[type="submit"]') : null;
    if(submit) {
        submit.disabled = false;
    }
    if(!errorBox) {
        error(message);
        return;
    }
    errorBox.textContent = message;
    errorBox.style.display = "block";
}

function hideFormError(errorID) {
    var errorBox = document.getElementById(errorID);
    if(errorBox) {
        errorBox.style.display = "none";
    }
}

// Whether the modal is open: an answer that arrives after it was closed
// shouldn't open it again.
function modalIsOpen() {
    var modal = document.getElementById("myModal");
    return !!modal && !modal.classList.contains("closed") && modal.style.display !== "none";
}

// Whether a refused save is about the name, which is fixed on a dialog's
// first step (a name already in use, or too short). The server marks such a
// refusal with field "name"; its wording can't be matched, as it may be
// translated.
function isNameError(result) {
    return !!result && result.field === "name";
}

// Whether a group name is shorter than the server accepts. The
// server trims the name and counts its UTF-8 bytes, so this does the same:
// counting characters would refuse names the server takes, like "Øyå".
function nameTooShort(name) {
    return new TextEncoder().encode(String(name).trim()).length < 5;
}

// The submit button of the open modal's form, disabled while it is sent.
// Returns false if it was already disabled: a save is under way.
function disableModalSubmit() {
    var submit = document.querySelector('#modalContent form button[type="submit"]');
    if(!submit) {
        return true;
    }
    if(submit.disabled) {
        return false;
    }
    submit.disabled = true;
    return true;
}

function freezerScrolling(freeze) {
    if(freeze) {
        document.getElementsByTagName("BODY")[0].style.overflow = 'hidden';
    } else {
        document.getElementsByTagName("BODY")[0].style.overflow = 'scroll';
    }
}

function enumerateUserDisplayNames(users, nameField = "displayName") {
    const nameCounts = new Map();

    function getUniqueName(name) {
        // Get the current count for this name
        const count = nameCounts.get(name) || 0;

        if (count === 0) {
            // Name is unique, mark it used
            nameCounts.set(name, 1);
            return name;
        }

        // Increment count and generate a new name with a suffix
        const newName = `${name} (${count + 1})`;

        // Update the count for the original name
        nameCounts.set(name, count + 1);

        // Check if the new name itself conflicts
        return getUniqueName(newName);
    }

    // Iterate over the array and update names
    users.forEach(user => {
        if (user.first_name && user.last_name) {
            displayName = user.first_name + " " + user.last_name
            user.last_name = getUniqueName(user[nameField]);
        }
    });

    return users;
}

function getGroupMemberProfileImage(userID, divID) {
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
                if(!result.default) {
                    placeGroupMemberProfileImage(result.image, divID)
                }
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID + "/image?thumbnail=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function placeGroupMemberProfileImage(imageBase64, divID) {
    var image = document.getElementById(divID)
    image.style.backgroundSize = "cover"
    image.innerHTML = ""
    image.style.backgroundImage = `url('${imageBase64}')`
    image.style.backgroundPosition = "center center"
}

function addUniqueDisplayNames(users, nameField = "displayName") {
    const nameCounts = new Map();

    function getUniqueName(name) {
        const count = nameCounts.get(name) || 0;

        if (count === 0) {
            nameCounts.set(name, 1);
            return name;
        }

        const newName = `${name} (${count + 1})`;
        nameCounts.set(name, count + 1);
        return getUniqueName(newName);
    }

    function processUser(user) {
        if (user.first_name && user.last_name) {
            const baseName = user.first_name + " " + user.last_name;
            user[nameField] = getUniqueName(baseName);
        } else if (user.first_name) {
            user[nameField] = getUniqueName(user.first_name);
        } else if (user.last_name) {
            user[nameField] = getUniqueName(user.last_name);
        } else {
            user[nameField] = getUniqueName(t("Anonymous"));
        }
    }

    if (Array.isArray(users)) {
        users.forEach(user => processUser(user));
    } else if (typeof users === "object" && users !== null) {
        Object.values(users).forEach(user => processUser(user));
    }

    return users;
}

function addUniqueDisplayNamesForObjects(objects, nameField = "displayName") {
    const nameCounts = new Map();

    function getUniqueName(name) {
        const count = nameCounts.get(name) || 0;

        if (count === 0) {
            nameCounts.set(name, 1);
            return name;
        }

        const newName = `${name} (${count + 1})`;
        nameCounts.set(name, count + 1);
        return getUniqueName(newName);
    }

    function processUser(object) {
        if (object.name) {
            const baseName = object.name;
            user[nameField] = getUniqueName(baseName);
        } else {
            user[nameField] = getUniqueName(t("Anonymous"));
        }
    }

    if (Array.isArray(objects)) {
        objects.forEach(user => processUser(objects));
    } else if (typeof objects === "object" && users !== null) {
        Object.values(objects).forEach(object => processUser(object));
    }

    return objects;
}

// The datalist pickers (members, groups, wishlists) keep two lists:
// "userList", the names the input suggests, and "userIDList", each entry's ID
// with its name as text. Both are built escaped, so a name with &, < or >
// shows and matches exactly as typed. entries: [{id, name}].
function pickerDatalistsHTML(entries) {
    var names = '<datalist id="userList">';
    var ids = '<datalist id="userIDList">';
    entries.forEach(function(entry) {
        var name = escapeHTML(entry.name);
        names += `<option value="${name}">${name}</option>`;
        ids += `<option value="${escapeHTML(entry.id)}">${name}</option>`;
    });
    return names + '</datalist>' + ids + '</datalist>';
}

// The name of the picker entry with this ID, or "" if it isn't offered.
function pickerNameForID(id) {
    var list = document.getElementById("userIDList");
    var options = list ? list.children : [];
    for(var index = 0; index < options.length; index++) {
        if(options[index].value == id) {
            return options[index].textContent;
        }
    }
    return "";
}

// Removes the first option of the datalist listID that matches, and returns
// it, or null.
function takePickerOption(listID, matches) {
    var list = document.getElementById(listID);
    var options = list ? list.children : [];
    for(var index = 0; index < options.length; index++) {
        if(matches(options[index])) {
            var option = options[index];
            option.remove();
            return option;
        }
    }
    return null;
}

// Moves the entry named in the picker's input (inputID) out of the datalists
// and into #newMembers, shown as kind says: {icon, iconClass, title,
// removeTitle, invalid}. Alerts kind.invalid when the input names no entry
// still on offer, and returns the picked ID, or "".
function addPickedEntryToSelection(inputID, kind) {
    var input = document.getElementById(inputID);
    var name = input.value;
    if(!name) {
        return "";
    }

    var idOption = takePickerOption("userIDList", function(option) {
        return option.textContent === name;
    });
    if(!idOption || !idOption.value) {
        alert(kind.invalid);
        return "";
    }
    var id = idOption.value;
    takePickerOption("userList", function(option) {
        return option.value === name;
    });

    var html = `
        <div class="group-member hoverable-opacity" title="${escapeHTML(kind.title)}" id="newMember-${escapeHTML(id)}">
            <input type="hidden" class="newMember-value" value="${escapeHTML(id)}">
            <input type="hidden" class="newMember-name" value="${escapeHTML(name)}">

            <div class="group-title">
                <div class="profile-icon ${kind.iconClass}" id="group_member_image_wrapper_${escapeHTML(id)}">
                    <img class="icon-img " src="/assets/${kind.icon}" id="group_member_image_${escapeHTML(id)}">
                </div>

                <div class="group-title-text">
                    ${userText(name)}
                </div>
            </div>

            <div class="profile-icon clickable" ${onClick('removeUserFromSelection', String(id))} title="${escapeHTML(kind.removeTitle)}">
                <img class="icon-img " src="/assets/x.svg">
            </div>
        </div>
    `;

    document.getElementById("newMembers").insertAdjacentHTML("beforeend", html);
    input.value = "";
    return id;
}

function addUserToSelection() {
    var id = addPickedEntryToSelection("newMemberMail", {
        icon: "user.svg",
        iconClass: "icon-border icon-background",
        title: t("User"),
        removeTitle: t("Remove user"),
        invalid: t("Invalid user"),
    });
    if(id) {
        getGroupMemberProfileImage(id, `group_member_image_wrapper_${id}`);
    }
}

// Takes an entry back out of #newMembers and offers it in the datalists again.
function removeUserFromSelection(userID) {
    var children = document.getElementById("newMembers").children;
    for(var index = 0; index < children.length; index++) {
        var child = children[index];
        if(child.id !== "newMember-" + userID) {
            continue;
        }
        var name = child.querySelector(".newMember-name").value;
        child.remove();

        var nameOption = document.createElement("option");
        nameOption.value = name;
        nameOption.textContent = name;
        document.getElementById("userList").appendChild(nameOption);

        var idOption = document.createElement("option");
        idOption.value = userID;
        idOption.textContent = name;
        document.getElementById("userIDList").appendChild(idOption);
        return;
    }
}

function logInPageRedirect(errorMessage) {
    if(window.location.pathname !== "/login") {
        url = '/login'
        if(errorMessage) {
            url += '?error=' + encodeURI(errorMessage)
        }

        window.location = url;
        return true
    }
    return false
}

function verifyPageRedirect() {
    if(window.location.pathname !== "/verify") {
        window.location = '/verify';
        return true
    }
    return false
}

function accountPageRedirect() {
    if(window.location.pathname !== "/account") {
        window.location = '/account';
        return true
    }
    return false
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openExternalURL,
    pickLanguage,
    toggle_navbar,
    logout,
    toggleModal,
    addUserToSelection,
    removeUserFromSelection,
});

// Loads a user's picture into an avatar circle (a .profile-icon), replacing
// its default icon. A user without a picture keeps the icon.
function GetProfileImage(userID, divID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }

        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            console.log(e + ' - Response: ' + this.responseText);
            error(t("Could not reach API."));
            return;
        }

        if(result.error) {
            error(translateAPIMessage(result.error));
        } else if(!result.default) {
            PlaceProfileImage(result.image, divID);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID + "/image?thumbnail=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// Shows a picture in the avatar circle with the given ID, if it's still on
// the page.
function PlaceProfileImage(imageBase64, divID) {
    var image = document.getElementById(divID);
    if(!image) {
        return;
    }
    image.style.backgroundSize = "cover";
    image.innerHTML = "";
    image.style.backgroundImage = `url('${imageBase64}')`;
    image.style.backgroundPosition = "center center";
}

function load_page(result) {

    if(result !== false) {
       
        try {

            var login_data = JSON.parse(result);

            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            admin = login_data.data.admin;
            adminSelfID = login_data.data.id;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            admin = false;
        }

        showAdminMenu(admin)

    } else {
        var email = ""
        var first_name = ""
        var last_name = ""
    }

    try {
        string_index = document.URL.lastIndexOf('/');
        wishlist_id = document.URL.substring(string_index+1);

        group_id = 0
    }
    catch {
        group_id = 0
        wishlist_id = 0
    }

   var html = `
        <!-- The Modal -->
        <div id="myModal" class="modal closed">
            <span class="close clickable" style="padding: 0 0.25em;" data-on-click="toggleModal">&times;</span>
            <div class="modalContent" id="modalContent">
            </div>
            <div id="caption"></div>
        </div>

        <div class="modules" id="admin-page">
            
            <div class="server-info" id="server-info">
                <h3 id="server-info-title">${t("Server info")}</h3>
                <div id="server-info-body">
                    <div class="server-info-line"><div class="server-info-title">${t("Loading")}</div><div class="server-info-value is-muted">…</div></div>
                </div>
            </div>

            <div class="invites" id="invites">
                <h3 id="invitation-module-title">${t("Invites")}</h3>
                <div class="invite-list" id="invite-list">
                </div>
                <button type="submit" data-on-click="generate_invite" id="generate_invite_button" style=""><img src="assets/plus.svg" class="btn_logo"><p2>${t("Generate")}</p2></button>
            
            </div>

            <div class="users-module" id="users-module">
                <h3 id="users-module-title">${t("Users")}</h3>
                <div class="invite-list" id="user-list">
                </div>
            </div>

            <div class="currency-module" id="currency-module">

                <h3 id="currency-module-title">${t("Currency")}</h3>

                <input type="text" name="currency" id="currency" placeholder="${t("What currency can wishes be listed in?")}" value="" autocomplete="off" required />

                <input class="clickable" style="margin-top: 0.5em;" type="checkbox" id="currency-padding" name="currency-padding" value="confirm" >
                <label for="currency-padding" class="clickable">${t("Pad the currency string")}</label><br>

                <input class="clickable" style="margin-top: 1em;" type="checkbox" id="currency-left" name="currency-left" value="confirm" >
                <label for="currency-left" class="clickable">${t("Currency on the left side")}</label><br>

                <button type="submit" data-on-click="update_currency" id="update_currency_button" style=""><img src="assets/check.svg" class="btn_logo"><p2>${t("Update")}</p2></button>

            </div>

            <div class="security-module" id="security-module">

                <h3 id="security-module-title">${t("Security")}</h3>

                <input class="clickable" style="margin-top: 0.5em;" type="checkbox" id="mfa-enforced" name="mfa-enforced" value="confirm" >
                <label for="mfa-enforced" class="clickable">${t("Require all local users to set up two-factor authentication")}</label><br>

                <input class="clickable" style="margin-top: 1em;" type="checkbox" id="mfa-recovery-codes" name="mfa-recovery-codes" value="confirm" >
                <label for="mfa-recovery-codes" class="clickable">${t("Issue recovery codes when users enroll")}</label><br>

                <button type="submit" data-on-click="update_server_settings" id="update_security_button" style=""><img src="assets/check.svg" class="btn_logo"><p2>${t("Update")}</p2></button>

            </div>

            <div class="oauth-clients-module" id="oauth-clients-module">

                <h3 id="oauth-clients-title">${t("Connected apps")}</h3>

                <div class="oauth-client-list" id="oauth-client-list"></div>

            </div>

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Ultimate power");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();

        if(!admin) {
            document.getElementById('content').innerHTML = "...";
            error(t("You are not an admin."))
        } else {
            get_server_info();
            get_invites();
            get_users();
            get_currency();
            get_oauth_clients();
        }

    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function get_server_info() {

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

                place_server_info(result.server)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/server/info");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

// Escape untrusted config strings before injecting them into the panel.
function escapeServerInfo(value) {
    return String(value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
}

// Build one label + value chip. kind: "text" | "mono" | "bool" | "warn".
function serverInfoRow(label, value, kind) {
    var chip;

    if(kind === "bool") {
        chip = value
            ? '<div class="server-info-value is-on">' + t("Enabled") + '</div>'
            : '<div class="server-info-value is-off">' + t("Disabled") + '</div>';
    } else {
        var text = (value === null || value === undefined) ? "" : String(value);
        if(text.trim() === "") {
            chip = '<div class="server-info-value is-muted">' + t("Not set") + '</div>';
        } else if(kind === "warn") {
            chip = '<div class="server-info-value is-warn">' + escapeServerInfo(text) + '</div>';
        } else if(kind === "mono") {
            chip = '<div class="server-info-value is-mono">' + escapeServerInfo(text) + '</div>';
        } else {
            chip = '<div class="server-info-value">' + escapeServerInfo(text) + '</div>';
        }
    }

    return '<div class="server-info-line"><div class="server-info-title">' + escapeServerInfo(label) + '</div>' + chip + '</div>';
}

// Wrap a set of rows under a small section heading.
function serverInfoGroup(title, rows) {
    return '<div class="server-info-group"><div class="server-info-group-title">' + escapeServerInfo(title) + '</div>' + rows.join("") + '</div>';
}

// "15 minutes", "1 day"; empty for a missing value so the row reads "Not set".
function pluralUnit(count, unit) {
    if(count === null || count === undefined) {
        return "";
    }
    return formatDuration(count, unit);
}

function place_server_info(server_info) {
    var groups = [];

    // Application
    var application = [
        serverInfoRow(t("Name"), server_info.app_name, "text"),
        serverInfoRow(t("Version"), server_info.poenskelisten_version, "text"),
        serverInfoRow(t("Environment"), server_info.poenskelisten_environment, "text"),
        (server_info.poenskelisten_external_url || "").trim() === ""
            ? serverInfoRow(t("External URL"), ((server_info.poenskelisten_additional_urls || []).length === 0
                ? t("Not set: login only works from {url}", {url: server_info.oauth_issuer})
                : t("Not set: links and single sign-on use {url}", {url: server_info.oauth_issuer})), "warn")
            : serverInfoRow(t("External URL"), server_info.poenskelisten_external_url, "mono"),
        serverInfoRow(t("Additional URLs"), (server_info.poenskelisten_additional_urls || []).join(", "), "mono"),
        serverInfoRow(t("Trusted proxies"), (server_info.poenskelisten_trusted_proxies || []).join(", "), "mono"),
        serverInfoRow(t("Port"), server_info.poenskelisten_port, "text"),
        serverInfoRow(t("Timezone"), server_info.timezone, "text"),
        serverInfoRow(t("Log level"), server_info.poenskelisten_log_level, "text")
    ];
    if((server_info.poenskelisten_environment || "").toLowerCase() === "test") {
        application.push(serverInfoRow(t("Test email"), server_info.poenskelisten_test_email, "mono"));
    }
    groups.push(serverInfoGroup(t("Application"), application));

    // Database
    var database = [ serverInfoRow(t("Type"), server_info.database_type, "text") ];
    if((server_info.database_type || "").toLowerCase() === "sqlite") {
        database.push(serverInfoRow(t("File"), server_info.database_location, "mono"));
    } else {
        database.push(serverInfoRow(t("Name"), server_info.database_name, "text"));
        database.push(serverInfoRow(t("Host"), server_info.database_host, "mono"));
        database.push(serverInfoRow(t("Port"), server_info.database_port, "text"));
        database.push(serverInfoRow(t("SSL"), server_info.database_ssl, "bool"));
    }
    groups.push(serverInfoGroup(t("Database"), database));

    // Email
    var email = [ serverInfoRow(t("Status"), server_info.smtp_enabled, "bool") ];
    if(server_info.smtp_enabled) {
        email.push(serverInfoRow(t("Host"), server_info.smtp_host, "mono"));
        email.push(serverInfoRow(t("Port"), server_info.smtp_port, "text"));
        email.push(serverInfoRow(t("From"), server_info.smtp_from, "mono"));
    }
    groups.push(serverInfoGroup(t("Email"), email));

    // Single sign-on
    var sso = [ serverInfoRow(t("Status"), server_info.oidc_enabled, "bool") ];
    if(server_info.oidc_enabled) {
        sso.push(serverInfoRow(t("Provider"), server_info.oidc_provider_name, "text"));
        sso.push(serverInfoRow(t("Issuer"), server_info.oidc_issuer_url, "mono"));
        sso.push(serverInfoRow(t("Client ID"), server_info.oidc_client_id, "mono"));
        sso.push(serverInfoRow(t("Redirect URL"), server_info.oidc_redirect_url, "mono"));
        sso.push(serverInfoRow(t("Auto-create users"), server_info.oidc_auto_create_users, "bool"));
        sso.push(serverInfoRow(t("Password login"), server_info.local_login_enabled, "bool"));
    }
    groups.push(serverInfoGroup(t("Single sign-on"), sso));

    // Security
    groups.push(serverInfoGroup(t("Security"), [
        serverInfoRow(t("Require MFA"), server_info.mfa_enforced, "bool"),
        serverInfoRow(t("Recovery codes"), server_info.mfa_recovery_codes_enabled, "bool"),
        serverInfoRow(t("Access token lifetime"), pluralUnit(server_info.access_token_minutes, "minute"), "text"),
        serverInfoRow(t("Login lasts"), pluralUnit(server_info.refresh_token_days, "day"), "text")
    ]));

    // AI assistants: registering third-party apps is only possible while MCP is on.
    var mcp = [ serverInfoRow(t("Status"), server_info.mcp_enabled, "bool") ];
    if(server_info.mcp_enabled) {
        mcp.push(serverInfoRow(t("Endpoint"), server_info.mcp_endpoint, "mono"));
    }
    mcp.push(serverInfoRow(t("App registration"), server_info.mcp_enabled, "bool"));
    groups.push(serverInfoGroup(t("AI assistants (MCP)"), mcp));

    document.getElementById("server-info-body").innerHTML = groups.join("");

    // Keep the editable security toggles in sync with the reported state.
    document.getElementById('mfa-enforced').checked = server_info.mfa_enforced === true
    document.getElementById('mfa-recovery-codes').checked = server_info.mfa_recovery_codes_enabled === true
}

function update_server_settings() {

    var mfaEnforced = document.getElementById('mfa-enforced').checked;
    var mfaRecoveryCodes = document.getElementById('mfa-recovery-codes').checked;

    var form_data = JSON.stringify({ "mfa_enforced" : mfaEnforced, "mfa_recovery_codes_enabled" : mfaRecoveryCodes });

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
                success(translateAPIMessage(result.message))
                document.getElementById('mfa-enforced').checked = result.mfa_enforced === true
                document.getElementById('mfa-recovery-codes').checked = result.mfa_recovery_codes_enabled === true
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/server/settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function get_invites() {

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

                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/invites");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function place_invites(invites_array) {
    var html = ``;
    
    if(invites_array.length == 0) {
        html = `
            <div id="" class="invitation-object">
                <p id="" style="margin: 0.5em; text-align: center;">...</p>
            </div>
        `;
    } else {
        for(var i = 0; i < invites_array.length; i++) {
            html += `
                <div id="" class="invitation-object">
                    <div class="leaderboard-object-code">
                        ${t("Code: {code}", {code: invites_array[i].invite_code})}
                    </div>
            `;

            if(invites_array[i].invite_used) {
                html += `
                        <div class="leaderboard-object-user clickable" ${onClick('GetUserData', String(invites_array[i].user.id))}>
                            ${t("Used by: {name}", {name: invites_array[i].user.first_name + " " + invites_array[i].user.last_name})}
                        </div>
                    `;
            } else {
                html += `
                        <div class="leaderboard-object-user">
                            ${t("Not used")}
                        </div>
                        <img class="icon-img clickable" ${onClick('delete_invite', String(invites_array[i].id))} src="/assets/trash-2.svg"></img>
                    `;
            }

            html += `</div>`;

        }
        
    }

    document.getElementById("invite-list").innerHTML = html

    return
}

function generate_invite() {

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

                success(translateAPIMessage(result.message))
                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/invites");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function delete_invite(invide_id) {

    if(!confirm(t("Are you sure you want to delete this invite?"))) {
        return
    }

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

                success(translateAPIMessage(result.message))
                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/invites/" + invide_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function get_currency() {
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
                //console.log(result)
                document.getElementById('currency').value = result.currency;
                document.getElementById('currency-padding').checked = result.padding;
                document.getElementById('currency-left').checked = result.left;
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/currency");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function update_currency() {

    var currency = document.getElementById('currency').value;
    var padding = document.getElementById('currency-padding').checked;
    var left = document.getElementById('currency-left').checked;

    var form_obj = { 
        "poenskelisten_currency" : currency,
        "poenskelisten_currency_pad": padding,
        "poenskelisten_currency_left": left
    };

    var form_data = JSON.stringify(form_obj);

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

                success(translateAPIMessage(result.message))
                document.getElementById('currency').value = result.currency;
                document.getElementById('currency-padding').checked = result.padding;
                document.getElementById('currency-left').checked = result.left;
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/currency/update");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;

}

function get_oauth_clients() {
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
                place_oauth_clients(result.clients);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/oauth/clients");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function place_oauth_clients(clients) {
    var html = "";
    if(!clients || clients.length === 0) {
        html = `<div class="invitation-object"><p style="margin: 0.5em; text-align: center;">...</p></div>`;
    } else {
        for(var i = 0; i < clients.length; i++) {
            var c = clients[i];
            var name = (c.client_name && c.client_name.trim() !== "") ? c.client_name : c.client_id;
            var label = c.enabled ? escapeServerInfo(name) : t("{name} (revoked)", {name: escapeServerInfo(name)});

            html += `<div class="invitation-object">`;
            html += `<div class="leaderboard-object-code">${label}</div>`;

            if(c.is_first_party) {
                html += `<div class="leaderboard-object-user">${t("Built-in")}</div>`;
            } else if(c.enabled) {
                html += `<img class="icon-img clickable" ${onClick('revoke_oauth_client', String(escapeServerInfo(c.client_id)))} src="/assets/trash-2.svg" title="${t("Revoke")}"></img>`;
            } else {
                html += `<div class="leaderboard-object-user">${t("Revoked")}</div>`;
            }

            html += `</div>`;
        }
    }
    document.getElementById("oauth-client-list").innerHTML = html;
}

function revoke_oauth_client(clientID) {
    if(!confirm(t("Revoke this app's access? It will need to be authorized again."))) {
        return;
    }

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
                success(translateAPIMessage(result.message));
                get_oauth_clients();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/oauth/clients/" + clientID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Every account, including the ones no invite code leads to: the first user,
// accounts created by single sign-on and, when invites aren't required,
// self-registered ones.
var adminUsers = null;

// The signed-in admin, who can't change their own administrator rights.
var adminSelfID = null;

// Accounts that sign in through the identity provider: created by single
// sign-on, or local accounts their owners have linked to it.
function isSSOUser(user_object) {
    return user_object.auth_source === "oidc" || user_object.oidc_linked === true;
}

function signInMethodLabel(user_object) {
    if(user_object.auth_source === "oidc") {
        return t("Single sign-on");
    } else if(user_object.oidc_linked) {
        return t("Password and single sign-on");
    }
    return t("Password");
}

function identityProviderName() {
    return (typeof OIDC_PROVIDER_NAME === "string" && OIDC_PROVIDER_NAME.trim() !== "") ? OIDC_PROVIDER_NAME : t("the identity provider");
}

// The app name as plain text, for confirm(). The template fills it in
// HTML-escaped for markup, so a name like "Tom & Jerry's" would otherwise show
// its entities. A backtick literal, since the escaping keeps backticks and ${
// out but not line breaks. DOMParser doesn't run scripts or load anything.
function appNameText() {
    return new DOMParser().parseFromString(`{{.appName}}`, "text/html").documentElement.textContent;
}

function get_users() {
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
                adminUsers = result.users || [];
                place_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/users");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// The server sends the active accounts sorted by name.
function place_users() {
    if(adminUsers === null) {
        return;
    }

    document.getElementById("users-module-title").textContent = t("Users ({number})", {number: adminUsers.length});

    var html = "";
    for(var i = 0; i < adminUsers.length; i++) {
        var user_object = adminUsers[i];
        // A <button> holds only phrasing content, so the row is built of spans.
        var labels = `<span class="server-info-value">${escapeServerInfo(signInMethodLabel(user_object))}</span>`;
        if(user_object.admin) {
            labels += `<span class="server-info-value">${t("Administrator")}</span>`;
        }
        if(user_object.auth_source !== "oidc" && user_object.mfa_enabled) {
            labels += `<span class="server-info-value">${t("Two-factor")}</span>`;
        }

        html += `
            <button type="button" class="invitation-object admin-user" ${onClick('GetUserData', String(user_object.id))} title="${t("Show account")}">
                <span class="admin-user-row">
                    <span class="profile-icon icon-border icon-background" id="admin_user_image_${escapeServerInfo(user_object.id)}">
                        <img class="icon-img" src="/assets/user.svg" alt="">
                    </span>
                    <span class="admin-user-text">
                        <span>${escapeServerInfo(user_object.first_name + " " + user_object.last_name)}</span>
                        <span class="admin-user-email">${escapeServerInfo(user_object.email)}</span>
                    </span>
                </span>
                <span class="admin-user-labels">${labels}</span>
            </button>
        `;
    }

    document.getElementById("user-list").innerHTML = html;

    for(var j = 0; j < adminUsers.length; j++) {
        GetProfileImage(adminUsers[j].id, "admin_user_image_" + adminUsers[j].id);
    }
}

function GetUserData(userID) {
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
                PlaceUserDataInModal(result.user)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/users/" + userID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;
}

function PlaceUserDataInModal(user_object) {
    // parse date object
    try {
        var date = new Date(Date.parse(user_object.created_at));
        var date_string = GetDateString(date)
    } catch(e) {
        var date_string = t("Error")
        console.log("Join date error: " + e)
    }

    var ssoAccount = isSSOUser(user_object);
    // Two-factor authentication guards password sign-ins; an account that only
    // signs in through the identity provider has none to manage here.
    var passwordAccount = user_object.auth_source !== "oidc";

    // A deleted account has no e-mail address left: deleting freed it.
    var details = [
        t("Name: {name}", {name: user_object.first_name + " " + user_object.last_name}),
    ];
    if(user_object.email) {
        details.push(t("Email: {email}", {email: user_object.email}));
    }
    details.push(
        t("Joined: {date}", {date: date_string}),
        t("Administrator: {answer}", {answer: user_object.admin ? t("Yes") : t("No")}),
        t("Sign-in: {method}", {method: signInMethodLabel(user_object)})
    );
    if(passwordAccount) {
        details.push(user_object.mfa_enabled ? t("Two-factor: Enabled") : t("Two-factor: Disabled"));
    }
    details.push(user_object.enabled ? t("Status: Active") : t("Status: Deleted"));

    // A deleted account has nothing left to sign out of or delete.
    var actions = "";
    if(user_object.enabled) {
        actions += `<button id="revoke-sessions-button" ${onClick('adminRevokeUserSessions', String(user_object.id), ssoAccount)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Sign out everywhere")}</button>`;
        if(passwordAccount && user_object.mfa_enabled) {
            actions += `<button id="delete-mfa-button" ${onClick('adminDeleteUserMFA', String(user_object.id))} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Delete two-factor authentication")}</button>`;
        }
        // Not offered on your own account: the server refuses it, so nobody
        // removes the last admin by mistake.
        if(user_object.id != adminSelfID) {
            if(user_object.admin) {
                actions += `<button id="admin-rights-button" ${onClick('adminSetUserAdmin', String(user_object.id), false)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Remove administrator rights")}</button>`;
            } else {
                actions += `<button id="admin-rights-button" ${onClick('adminSetUserAdmin', String(user_object.id), true)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Make administrator")}</button>`;
            }
        }
        // A reset link sets a password, which an account that only signs in
        // through the identity provider doesn't use.
        if(passwordAccount) {
            actions += `<button id="password-reset-button" ${onClick('adminIssuePasswordReset', String(user_object.id))} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Create a password reset link")}</button>`;
            actions += `<div id="password-reset-result" class="password-reset-result"></div>`;
        }
        actions += `<button id="delete-user-button" class="button-danger" ${onClick('deleteUser', String(user_object.id), ssoAccount)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">${t("Delete user")}</button>`;
        if(ssoAccount) {
            actions += `<p class="admin-user-note">${t("Deleting the user removes their {appName} account only. Their account at {provider} is not deleted.", {appName: `{{.appName}}`, provider: escapeServerInfo(identityProviderName())})}</p>`;
        }
    }

    html = `
        <div class="user-wrapper">
            <div class="profile-icon icon-border icon-background" id="wishlist_owner_image_${escapeServerInfo(user_object.id)}" style="width: 5em; height: 5em;">
                <img class="icon-img " src="/assets/user.svg" id="wishlist_owner_image_img_${escapeServerInfo(user_object.id)}">
            </div>
            <div class="user-infolist">
                ${details.map(escapeServerInfo).join("<br>")}
            </div>
        </div>

        <div id="user-input" class="user-input" style="width: 100%;">
            ${actions}
        </div>
    `;

    toggleModal(html);
    // A deleted account's picture is no longer served.
    if(user_object.enabled) {
        GetProfileImage(user_object.id, `wishlist_owner_image_${user_object.id}`)
    }
}

function GetProfileImage(userID, divID) {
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
                    PlaceProfileImage(result.image, divID)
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

function PlaceProfileImage(imageBase64, divID) {
    var image = document.getElementById(divID)
    image.style.backgroundSize = "cover"
    image.innerHTML = ""
    image.style.backgroundImage = `url('${imageBase64}')`
    image.style.backgroundPosition = "center center"
}

function adminDeleteUserMFA(userID) {
    if(!confirm(t("Remove two-factor authentication for this user? They will be able to log in with just their password."))) {
        return;
    }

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
                toggleModal(false);
                success(translateAPIMessage(result.message));
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID + "/mfa");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function adminRevokeUserSessions(userID, ssoAccount) {
    var message = t("Sign this user out of all their sessions? They will need to log in again everywhere.");
    if(ssoAccount) {
        message += "\n\n" + t("This signs them out of {appName} only, not out of {provider}.", {appName: appNameText(), provider: identityProviderName()});
    }
    if(!confirm(message)) {
        return;
    }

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
                toggleModal(false);
                success(translateAPIMessage(result.message));
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID + "/sessions");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function adminSetUserAdmin(userID, makeAdmin) {
    var question = makeAdmin
        ? t("Make this user an administrator? They will get full control of this instance.")
        : t("Remove this user's administrator rights? They will be signed out everywhere.");
    if(!confirm(question)) {
        return;
    }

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
                toggleModal(false);
                success(translateAPIMessage(result.message));
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/users/" + userID + "/admin");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({admin: makeAdmin}));
    return;
}

// Shows the link in the window, for the admin to pass on: the user may have
// no working e-mail, or the instance no SMTP.
function adminIssuePasswordReset(userID) {
    if(!confirm(t("Create a password reset link for this user? Their current password keeps working until the link is used."))) {
        return;
    }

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
                var note = t("Give this link to the user. It works once, for 24 hours.");
                if(result.emailed) {
                    note += " " + t("It was also sent to them by e-mail.");
                }
                document.getElementById("password-reset-result").innerHTML = `
                    <p>${escapeHTML(note)}</p>
                    <input type="text" id="password-reset-link" readonly value="${escapeHTML(result.link)}" data-on-click="selectPasswordResetLink">
                `;
                selectPasswordResetLink();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/users/" + userID + "/password/reset");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function selectPasswordResetLink() {
    var input = document.getElementById("password-reset-link");
    input.focus();
    input.select();
}

function deleteUser(userID, ssoAccount) {
    var message = t("Are you sure you want to delete this user?");
    if(ssoAccount) {
        message += "\n\n" + t("This deletes their {appName} account only. Their account at {provider} is not deleted.", {appName: appNameText(), provider: identityProviderName()});
    }
    if(!confirm(message)) {
        return;
    }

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
                toggleModal(false);
                success(translateAPIMessage(result.message));
                get_invites();
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    update_server_settings,
    generate_invite,
    delete_invite,
    update_currency,
    revoke_oauth_client,
    GetUserData,
    adminDeleteUserMFA,
    adminRevokeUserSessions,
    adminSetUserAdmin,
    adminIssuePasswordReset,
    selectPasswordResetLink,
    deleteUser,
});

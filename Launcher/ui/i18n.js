"use strict";
// UI strings. Hebrew is the default language, English the fallback.
// {name} placeholders are filled from args. Message codes from Go (Msg.Code) live here too.
const I18N = {
  he: {
    "lang.he": "עברית (ישראל)", "lang.en": "אנגלית (ארצות הברית)", "lang.tip": "שפת הממשק",
    "win.zoomOut": "טקסט קטן יותר (Ctrl -)", "win.zoomIn": "טקסט גדול יותר (Ctrl +)",
    "win.min": "מזער", "win.close": "סגור",
    "nav.tools": "כלים", "nav.knowledge": "ידע",
    "nav.hosts": "הפניית שרת (hosts)", "nav.dup": "שכפול הלקוח",
    "nav.info": "מידע לא מתועד", "nav.links": "קישורים מומלצים",
    "who.admin": "🛡 רץ כמנהל מערכת", "who.user": "👤 משתמש רגיל<br>(יבקש הרשאות מנהל רק כשצריך)",
    "who.webview": "WebView2 {v}", "who.launcher": "גרסת המשגר {v}",

    "hosts.title": "הפניית GameSpy לשרת המעריצים",
    "hosts.hint": "מפנה את כתובות GameSpy הישנות לשרת שתבחר, על ידי עריכת הקובץ {path}. Windows יבקש הרשאות מנהל כשצריך.",
    "hosts.pointTo": "הפנה את הכתובות אל", "hosts.local": "המחשב הזה (127.0.0.1)", "hosts.custom": "כתובת IP של שרת המעריצים:",
    "hosts.domains": "כתובות", "hosts.reset": "איפוס לברירת מחדל",
    "hosts.apply": "החל הפניה!", "hosts.remove": "הסר הפניה",
    "hosts.checking": "בודק…", "hosts.active": "פעיל: {n} כתובות ← {ip}", "hosts.none": "אין הפניה",
    "hosts.cantRead": "לא ניתן לקרוא את hosts",
    "hosts.needIP": "קודם הקלד את כתובת ה-IP של שרת המעריצים.",
    "hosts.resetDone": "רשימת הכתובות אופסה לברירת המחדל ({n}).",
    "hosts.applying": "מפנה {n} כתובות אל {ip}", "hosts.removing": "מסיר הפניה",
    "hosts.applied": "{n} כתובות הופנו אל {ip}.", "hosts.removed": "כל ההפניות של Rising Eagle הוסרו.",

    "dup.title": "שכפול הלקוח",
    "dup.hint": "יוצר עותקים של RisingEagle.exe שאפשר להריץ במקביל על אותו מחשב (לבדיקות מרובות משתתפים). כל עותק כותב קובץ לוג {log} וקובץ {storage} משלו.",
    "dup.path": "הנתיב ל-RisingEagle.exe (אפשר לגרור לכאן מהסייר)", "dup.browse": "עיון…", "dup.options": "אפשרויות",
    "dup.count": "כמה עותקים (1-99)", "dup.log": "שינוי {from} ל-{to}", "dup.storage": "שינוי {from} ל-{to}",
    "dup.always": "(תמיד)", "dup.alwaysTip": "חובה, כדי שהעותקים לא יתנגשו על אותם קבצים",
    "dup.create": "צור עותקים!", "dup.needExe": "קודם בחר את RisingEagle.exe.",
    "dup.creating": "יוצר {n} עותקים",
    "dup.dropped": "נבחר: {path}", "dup.dropNotExe": "{name} אינו קובץ exe", "dup.dropNoPath": "לא ניתן לקרוא את הנתיב של {name}, השתמש ב'עיון…'", "dup.done": "נוצרו {n} עותקים ליד {exe} (‎_DUP00.exe עד {last}).",

    "nav.patch": "שינוי EXE", "patch.title": "שינוי EXE",
    "patch.hint": "שומר עותק של המשחק או של השרת עם השינויים שתסמן. עובד רק על שלושת הקבצים המקוריים, בכל שם קובץ, והם לא משתנים.",
    "patch.path": "קובץ EXE (אפשר לגרור לכאן מהסייר)",
    "patch.type.client": "לקוח (המשחק עצמו)", "patch.type.server": "שרת לא רשמי", "patch.type.official": "שרת רשמי (מדווח תוצאות ודרגות)",
    "patch.options": "שינויים", "patch.officialOnly": "רק בשרת הרשמי",
    "patch.noupdate": "ביטול עדכון אוטומטי", "patch.noupdate.tip": "לא מחפש עדכונים בהפעלה, גם בלי הפרמטר ‎-\u2060noautoupdate.",
    "patch.domain": "החלפת gamespy.com ב:", "patch.domain.tip": "כל 12 הכתובות של GameSpy. בדיוק 11 תווים, כמו rising2.net. חוסך את עריכת hosts.",
    "patch.http": "התחברות ב-http במקום https", "patch.http.tip": "נדרש לשרתי מעריצים, שאין להם את תעודת האבטחה של GameSpy.",
    "patch.nosign": "בלי בדיקת החתימה של GameSpy בהתחברות", "patch.nosign.tip": "נדרש לשרתי מעריצים: רק GameSpy יכלה לחתום. בלי הבדיקה, כל שרת שהמשחק פונה אליו מתקבל.",
    "patch.crc": "השוואת קבצי הנתונים במלואם (בינארי)", "patch.crc.tip": "במקור ההשוואה נעצרת באמצע רוב הקבצים. השרת וכל השחקנים צריכים את השינוי הזה, אחרת ההצטרפות נכשלת.",
    "patch.sameip": "דיווח תוצאות גם כשכל השחקנים מאותו IP", "patch.sameip.tip": "עדיין צריך שחקן בכל צד.",
    "patch.oneplayer": "דיווח תוצאות גם עם שחקן אחד", "patch.oneplayer.tip": "מבטל את כל התנאים לדיווח. מתאים לבדיקות.",
    "patch.save": "שמור עותק…", "patch.saving": "שומר עותק עם השינויים", "patch.done": "נשמר: {path}",
    "err.notOriginal": "הקובץ אינו אחד משלושת המקוריים: RisingEagle.exe או DedicatedServer.exe מ-2008, או Official_DedicatedServer_131.exe מ-2013. קובץ שכבר שונה לא מתקבל.",
    "err.exeDomain": "הדומיין חייב להיות תקין ובאורך {n} תווים בדיוק: {domain}", "err.sameExe": "בחר שם אחר, כדי לא לדרוס את הקובץ המקורי",

    "info.title": "מידע לא מתועד", "info.args": "פרמטרים ל-RisingEagle.exe", "info.admin": "F11 / ניהול שרת",
    "info.tcl": "קונסולת Tcl", "info.tclExample": "דוגמת Tcl",

    "links.title": "קישורים מומלצים", "links.refresh": "רענן",
    "links.online": "העדכני מ-GitHub releases", "links.offline": "עותק לא מקוון · פתח GitHub releases",
    "links.tip": "פתח את {url}", "links.fetching": "מוריד קישורים של הקהילה",
    "links.updated": "הקישורים עודכנו.", "links.fallback": "אין חיבור, מוצגים הקישורים המובנים ({err})",

    "exit.title": "יציאה", "exit.text": "בטוח שרוצים לצאת מהכול?", "exit.yes": "כן", "exit.no": "לא",
    "task.rising2": "Rising2", "task.reutils": "RE_Utils", "task.terminal": "מסוף", "task.discord": "Discord",
    "sample.packages": "חבילות", "sample.servers": "שרתים",
    "sample.sample": "אפליקציה לדוגמה עם נתונים מומצאים. 'התקן' ו'הצטרף' עדיין לא עושים דבר.",
    "net.tip": "חיבור מקומי",
    "con.boot": "RISING2 LAUNCHER // מאתחל", "con.ready": "WebView2 {v} תקין · hosts: {path}",
    "con.zoom": "גודל טקסט {pct}%", "con.lang": "השפה הוחלפה לעברית", "con.bootFail": "האתחול נכשל: {err}",
    "con.error": "שגיאה: {err}",

    "err.domain": "כתובת לא תקינה: {domain}", "err.ip": "כתובת ה-IP לא תקינה: {ip}",
    "err.noDomains": "רשימת הכתובות ריקה", "err.count": "מספר העותקים חייב להיות בין 1 ל-99",
    "err.notGameExe": "{text} לא נמצא בקובץ. האם זה RisingEagle.exe?",
    "err.lnk": "לא ניתן לקרוא לאן מפנה קיצור הדרך {name}",
    "err.settingsRead": "לא ניתן לקרוא את {file}, ההגדרות לא יישמרו עד שיתוקן או יימחק: {err}",
    "err.settingsWrite": "לא ניתן לשמור את {file}: {err}",
    "err.uacDeclined": "לא אושרו הרשאות מנהל, לא שונה דבר", "err.helper": "תהליך המנהל נכשל (קוד יציאה {code})",
    "err.system": "{detail}",
  },
  en: {
    "lang.he": "Hebrew (Israel)", "lang.en": "English (United States)", "lang.tip": "Interface language",
    "win.zoomOut": "Smaller text (Ctrl -)", "win.zoomIn": "Bigger text (Ctrl +)",
    "win.min": "Minimize", "win.close": "Close",
    "nav.tools": "Tools", "nav.knowledge": "Knowledge",
    "nav.hosts": "Hosts / Redirect", "nav.dup": "Duplicate Client",
    "nav.info": "Undocumented Info", "nav.links": "Suggested Links",
    "who.admin": "🛡 Running as admin", "who.user": "👤 Normal user<br>(asks for admin only when needed)",
    "who.webview": "WebView2 {v}", "who.launcher": "Launcher {v}",

    "hosts.title": "Redirect GameSpy to the fan server",
    "hosts.hint": "Points the old GameSpy domains to a server of your choice by editing {path}. Windows will ask for admin permission when needed.",
    "hosts.pointTo": "Point the domains to", "hosts.local": "This PC (127.0.0.1)", "hosts.custom": "Fan server IP:",
    "hosts.domains": "Domains", "hosts.reset": "reset to default",
    "hosts.apply": "Apply redirect!", "hosts.remove": "Remove redirect",
    "hosts.checking": "checking…", "hosts.active": "active: {n} domains → {ip}", "hosts.none": "not redirected",
    "hosts.cantRead": "can't read hosts",
    "hosts.needIP": "Type the fan server IP first.",
    "hosts.resetDone": "Domain list reset to default ({n}).",
    "hosts.applying": "Redirecting {n} domains to {ip}", "hosts.removing": "Removing redirect",
    "hosts.applied": "Redirected {n} domains to {ip}.", "hosts.removed": "Removed all Rising Eagle redirects.",

    "dup.title": "Duplicate client",
    "dup.hint": "Makes copies of RisingEagle.exe that can run side by side on this PC (for multiplayer testing). Each copy writes its own {log} log and {storage}.",
    "dup.path": "RisingEagle.exe path (or drag it here from Explorer)", "dup.browse": "Browse…", "dup.options": "Options",
    "dup.count": "How many copies (1-99)", "dup.log": "Change {from} to {to}", "dup.storage": "Change {from} to {to}",
    "dup.always": "(always)", "dup.alwaysTip": "Required, so the copies don't fight over the same files",
    "dup.create": "Create duplicates!", "dup.needExe": "Choose RisingEagle.exe first.",
    "dup.creating": "Creating {n} copies",
    "dup.dropped": "Selected: {path}", "dup.dropNotExe": "{name} is not an .exe", "dup.dropNoPath": "Can't read the path of {name}, use Browse…", "dup.done": "Created {n} copies next to {exe} (_DUP00.exe - {last}).",

    "nav.patch": "EXE Patch", "patch.title": "EXE Patch",
    "patch.hint": "Saves a copy of the game or the server with the changes you tick. Works only on the three original files, whatever their name, and doesn't change them.",
    "patch.path": "EXE file (or drag it here from Explorer)",
    "patch.type.client": "Client (the game itself)", "patch.type.server": "Unofficial server", "patch.type.official": "Official server (reports scores and ranks)",
    "patch.options": "Changes", "patch.officialOnly": "official only",
    "patch.noupdate": "Disable auto update", "patch.noupdate.tip": "Doesn't look for updates at startup, even without the -\u2060noautoupdate flag.",
    "patch.domain": "Change gamespy.com to:", "patch.domain.tip": "All 12 GameSpy addresses. Exactly 11 characters, like rising2.net. No need to edit the hosts file.",
    "patch.http": "Log in over http instead of https", "patch.http.tip": "Needed for fan servers, which don't have GameSpy's security certificate.",
    "patch.nosign": "Don't check GameSpy's signature at login", "patch.nosign.tip": "Needed for fan servers: only GameSpy could sign. Without the check, any server the game contacts is accepted.",
    "patch.crc": "Compare whole data files (binary)", "patch.crc.tip": "Originally the check stops partway through most files. The server and all players need this change, or joining fails.",
    "patch.sameip": "Report scores when all players have the same IP", "patch.sameip.tip": "Still needs a player on each side.",
    "patch.oneplayer": "Report scores with a single player", "patch.oneplayer.tip": "Removes every condition for reporting. Meant for testing.",
    "patch.save": "Save a copy…", "patch.saving": "Saving the patched copy", "patch.done": "Saved: {path}",
    "err.notOriginal": "Not one of the three originals: RisingEagle.exe or DedicatedServer.exe from 2008, or Official_DedicatedServer_131.exe from 2013. A file that was already patched isn't accepted.",
    "err.exeDomain": "The domain must be valid and exactly {n} characters long: {domain}", "err.sameExe": "Choose another name, so the original file isn't overwritten",

    "info.title": "Undocumented info", "info.args": "RisingEagle.exe args", "info.admin": "F11 / Server admin",
    "info.tcl": "Tcl console", "info.tclExample": "Tcl example",

    "links.title": "Suggested links", "links.refresh": "Refresh",
    "links.online": "latest from GitHub releases", "links.offline": "offline copy · open GitHub releases",
    "links.tip": "Open {url}", "links.fetching": "Fetching community links",
    "links.updated": "Links updated.", "links.fallback": "Offline, showing built-in links ({err})",

    "exit.title": "Exit", "exit.text": "Are you sure you want to exit from everything?", "exit.yes": "Yes", "exit.no": "No",
    "task.rising2": "Rising2", "task.reutils": "RE_Utils", "task.terminal": "Terminal", "task.discord": "Discord",
    "sample.packages": "Packages", "sample.servers": "Servers",
    "sample.sample": "Sample app with made-up data. Install and Join don't do anything yet.",
    "net.tip": "Local Area Connection",
    "con.boot": "RISING2 LAUNCHER // booting", "con.ready": "WebView2 {v} OK · hosts: {path}",
    "con.zoom": "Text size {pct}%", "con.lang": "Language switched to English", "con.bootFail": "BOOT FAILED: {err}",
    "con.error": "ERROR: {err}",

    "err.domain": "Not a valid domain: {domain}", "err.ip": "IP is not valid: {ip}",
    "err.noDomains": "The domain list is empty", "err.count": "Count must be 1-99",
    "err.notGameExe": "{text} not found in the exe. Is this RisingEagle.exe?",
    "err.lnk": "Can't read where the shortcut {name} points",
    "err.settingsRead": "Can't read {file}, settings won't be saved until it is fixed or deleted: {err}",
    "err.settingsWrite": "Can't save {file}: {err}",
    "err.uacDeclined": "Admin permission was declined, nothing changed", "err.helper": "Admin helper failed (exit code {code})",
    "err.system": "{detail}",
  },
};

// window.__settings: the saved settings file, from settings.js (made by Go).
let LANG = window.__settings?.lang || "he";
if (!I18N[LANG]) LANG = "he";

// t("hosts.applied", {n: 3, ip: "1.2.3.4"}). Also accepts a Go Msg {code, args}.
function t(key, args = {}) {
  if (key && typeof key === "object") return t(key.code, key.args || {});
  const s = I18N[LANG][key] ?? I18N.en[key] ?? key;
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in args ? String(args[k]) : m));
}

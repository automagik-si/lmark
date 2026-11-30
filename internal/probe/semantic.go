package probe

// The browser collects mechanical DOM evidence. Entity selection and all
// comparisons stay in the Go controller.
const semanticHelpers = `
const visible = e => {
	if (!e.getClientRects().length || e.closest('[hidden],[inert],[aria-hidden=true]')) return false;
	const details = e.closest("details:not([open])");
	if (details && !details.querySelector(":scope > summary")?.contains(e) && e !== details) return false;
	const style = getComputedStyle(e);
	return style.visibility === "visible" && style.display !== "none";
};
const text = e => (e.innerText ?? e.textContent ?? "").trim().replace(/\s+/g," ");
const role = e => e.getAttribute("role") || ({
	a:"link",button:"button",summary:"disclosure",select:e.multiple?"listbox":"combobox",
	input:e.type==="range"?"slider":e.type==="checkbox"?"checkbox":e.type==="radio"?"radio":"textbox",
	textarea:"textbox",h1:"heading",h2:"heading",h3:"heading",h4:"heading",h5:"heading",h6:"heading",
})[e.localName] || "";
const name = e => {
	const refs = e.getAttribute("aria-labelledby");
	if (refs) return refs.split(/\s+/).map(id => document.getElementById(id)).filter(Boolean).map(text).join(" ");
	return e.getAttribute("aria-label") || Array.from(e.labels ?? [], l => {
		const copy = l.cloneNode(true);
		copy.querySelectorAll("select,input,textarea,button").forEach(n=>n.remove());
		return text(copy);
	}).join(" ") || text(e) || e.getAttribute("title") || e.placeholder || "";
};
const elements = () => Array.from(document.querySelectorAll(
	'a[href],button,summary,select,input:not([type=hidden]),textarea,h1,h2,h3,h4,h5,h6,[role],[tabindex]'))
	.filter(visible);
const href = e => e.hasAttribute("href") ? new URL(e.getAttribute("href"),document.baseURI).href : "";
const fieldValues = root => {
	const fields=Object.create(null);
	for (const label of root?.querySelectorAll("dt,[role=term]") ?? []) {
		if (!visible(label)) continue;
		const item=label.nextElementSibling;
		if (item && visible(item) && item.matches("dd,[role=definition]")) (fields[text(label)]??=[]).push(text(item));
	}
	return fields;
};
const area = (e,horizontal=[.5,.25,.75]) => {
	const rect = e.getBoundingClientRect();
	const failed = {x:rect.x,y:rect.y,width:rect.width,height:rect.height,clear:false};
	for (const r of e.getClientRects()) {
		const left = Math.max(r.left,0), top = Math.max(r.top,0);
		const right = Math.min(r.right,innerWidth-1), bottom = Math.min(r.bottom,innerHeight-1);
		if (right<=left || bottom<=top) continue;
		for (const fy of [.5,.25,.75]) for (const fx of horizontal) {
			const x=left+(right-left)*fx, y=top+(bottom-top)*fy;
			const hit=document.elementFromPoint(x,y);
			if (hit && (e===hit || e.contains(hit))) return {x,y,width:rect.width,height:rect.height,clear:true};
		}
	}
	return failed;
};
`

const semanticPage = `(() => {` + semanticHelpers + `
const main = document.querySelector("main,[role=main]") || document.body;
return {
	url:location.href, ready:document.readyState,text:main ? text(main).slice(0,120000) : "",
	width:innerWidth,scrollWidth:document.documentElement.scrollWidth,fields:fieldValues(main),
	blocks:Array.from(main?.querySelectorAll("p,output,[role=status]") ?? []).filter(visible).map(text),
	flags:Array.from(main?.querySelectorAll("span,mark,strong,[role=status]") ?? []).filter(visible).map(text).filter(s=>s.length<=80),
	items:Array.from(main?.querySelectorAll("tr,li,article,[role=row],[role=listitem]") ?? []).filter(visible).map(e=>({
		text:text(e),links:Array.from(e.querySelectorAll("a[href]")).filter(visible).map(href),fields:fieldValues(e),
	})),
	elements:elements().map((e,index) => {
		const style = getComputedStyle(e), focused = e===document.activeElement;
		return {index,name:name(e),role:role(e),text:text(e).slice(0,300),href:href(e),chart:!!e.closest("svg,[role=graphics-document],[role=figure],figure"),
			parent:e.closest("nav,[role=navigation]") ? "navigation" : e.closest("main,[role=main]") ? "main" : "",
			value:e.value ?? "",options:Array.from(e.options ?? [], o=>o.label),
			optionValues:Array.from(e.options ?? [], o=>o.value),
			selected:e.selectedIndex ?? -1,tabIndex:e.tabIndex ?? -1,disabled:e.disabled || e.getAttribute("aria-disabled")==="true",
			focused,focusVisible:focused && e.matches(":focus-visible") && area(e).clear &&
				((style.outlineStyle!=="none" && parseFloat(style.outlineWidth)>0) || style.boxShadow!=="none" ||
				(!role(e) && e.tabIndex>=0 && style.borderStyle!=="none"))};
	}),
	tables:Array.from(main?.querySelectorAll("table,[role=table],[role=grid]") ?? []).filter(visible).map(t => {
		const rows=Array.from(t.querySelectorAll("tr,[role=row]")).filter(visible);
		const header=rows.find(r=>r.querySelector("th[scope=col],[role=columnheader]")) || rows[0];
		const cells=r=>Array.from(r?.querySelectorAll("th,td,[role=cell],[role=rowheader],[role=columnheader],[role=gridcell]") ?? []);
		return {name:t.caption ? text(t.caption) : name(t).slice(0,160),headers:cells(header).map(text),rows:rows.filter(r=>r!==header).map(r=>
			cells(r).map(c=>({text:text(c),links:Array.from(c.querySelectorAll("a[href]")).filter(visible).map(href)})))};
	}),
	media:Array.from(main?.querySelectorAll("video,audio,img") ?? []).filter(visible).map(m=>({
		role:m.localName,name:name(m) || m.alt || "",label:text(m.closest("figure")?.querySelector("figcaption") ?? m),url:m.currentSrc || m.src || "",
		loaded:m.localName==="img" ? m.complete && m.naturalWidth>0 : m.readyState>=2,
		failed:m.localName==="img" ? m.complete && !m.naturalWidth : !!m.error,time:m.currentTime || 0,
	})),
};
})()`

const interactionPoint = `(() => {` + semanticHelpers + `
const target = %s;
const empty={clear:false};
const e = elements()[target.Index];
if (!e || role(e)!==target.Role || name(e)!==target.Name || href(e)!==target.Href) return empty;
e.scrollIntoView({block:"center",inline:"nearest"});
return area(e,%s);
})()`

const semanticRegion = `(() => {` + semanticHelpers + `
const desired = %s;
const norm = s => s.toLowerCase().trim().replace(/\s+/g," ");
const results=Array.from(document.querySelectorAll("section,article,[role=region]")).filter(section=>{
	const heading=Array.from(section.children).find(e=>role(e)==="heading");
	return visible(section) && heading && desired.some(n=>norm(n)===norm(text(heading)));
});
return {fields:results.length===1 ? fieldValues(results[0]) : {}};
})()`

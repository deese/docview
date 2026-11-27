export namespace main {
	
	export class CatalogItem {
	    name: string;
	    title: string;
	    version: string;
	    size: number;
	    installed: boolean;
	    keywords: string[];
	
	    static createFrom(source: any = {}) {
	        return new CatalogItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.title = source["title"];
	        this.version = source["version"];
	        this.size = source["size"];
	        this.installed = source["installed"];
	        this.keywords = source["keywords"];
	    }
	}
	export class DocsetInfo {
	    id: string;
	    title: string;
	    entries: number;
	    ready: boolean;
	    keywords: string[];
	    landing: string;
	    hasIcon: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DocsetInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.entries = source["entries"];
	        this.ready = source["ready"];
	        this.keywords = source["keywords"];
	        this.landing = source["landing"];
	        this.hasIcon = source["hasIcon"];
	    }
	}
	export class TypeInfo {
	    type: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new TypeInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.count = source["count"];
	    }
	}

}

export namespace search {
	
	export class Result {
	    docsetId: string;
	    docset: string;
	    name: string;
	    type: string;
	    path: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.docsetId = source["docsetId"];
	        this.docset = source["docset"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.path = source["path"];
	        this.score = source["score"];
	    }
	}

}


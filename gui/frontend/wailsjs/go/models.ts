export namespace app {
	
	export class State {
	    configPath: string;
	    configName: string;
	    rulesCount: number;
	    running: boolean;
	    runningSince?: string;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configPath = source["configPath"];
	        this.configName = source["configName"];
	        this.rulesCount = source["rulesCount"];
	        this.running = source["running"];
	        this.runningSince = source["runningSince"];
	    }
	}

}

export namespace guictl {
	
	export class ImportResult {
	    added: number;
	    skipped: number;
	    errors?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.skipped = source["skipped"];
	        this.errors = source["errors"];
	    }
	}
	export class Rule {
	    id: string;
	    type: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new Rule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.value = source["value"];
	    }
	}

}


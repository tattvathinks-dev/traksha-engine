package com.tattvashila.traksha.data.api

interface IntegrityTokenProvider {
    suspend fun getToken(): String
}

class LocalDevelopmentIntegrityTokenProvider : IntegrityTokenProvider {
    override suspend fun getToken(): String = "local-development-integrity-token"
}

class IntegrityTokenProviderNotConfigured : IntegrityTokenProvider {
    override suspend fun getToken(): String {
        error("Configure the Play Integrity provider before using a non-debug build.")
    }
}
